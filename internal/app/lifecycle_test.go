package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/session"
)

var wipeOrder = []string{"cacheKey.Delete", "cache.Wipe", "session.Delete"}

// assertWiped checks the order key → cache → session and the end state.
func assertWiped(t *testing.T, h *harness) {
	t.Helper()
	eventually(t, "unpaired", func() bool { return !h.ctrl.Status().Paired })
	eventually(t, "wipe done", func() bool { return len(h.log.list()) >= len(wipeOrder) })
	ops := h.log.list()
	if !slices.Equal(ops[:len(wipeOrder)], wipeOrder) {
		t.Fatalf("wipe order %v, want %v first", ops, wipeOrder)
	}
	if h.secrets.saved() != nil {
		t.Fatal("session survived")
	}
	if len(h.ctrl.Conversations()) != 0 {
		t.Fatal("RAM window survived")
	}
}

func TestFatalAuthWipesInOrder(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.pair()
	h.spy.SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, domain.ErrSessionRevoked)
	assertWiped(t, h)
}

func TestLogoutUnpairsAndWipes(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	c.Logout()
	assertWiped(t, h)
	if c.Status().HasBanner(view.BannerUnpairFailed) {
		t.Fatal("unpair failure banner after a good unpair")
	}
}

// R-KC-5: an offline logout still wipes everything and tells the user.
func TestLogoutWhenUnpairFailsStillWipes(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	h.spy.unpairErr = domain.ErrNotConnected
	c.Logout()
	assertWiped(t, h)
	if !c.Status().HasBanner(view.BannerUnpairFailed) {
		t.Fatal("no banner telling the user to remove the device on the phone")
	}
}

// R-CA-7: a failed key shred is reported; the wipe goes on; no new data is
// sealed under a key that should be gone.
func TestLogoutWhenKeyShredFails(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	h.keys.mu.Lock()
	h.keys.deleteErr = session.ErrUnavailable
	h.keys.mu.Unlock()
	c.Logout()
	assertWiped(t, h)
	st := c.Status()
	if !st.HasBanner(view.BannerCacheKeyDeleteFailed) {
		t.Fatalf("banners %v, want key-delete-failed", st.Banners)
	}
	if _, err := os.Stat(h.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cache directory survived")
	}
}

func TestClearCacheKeepsSession(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	c.ClearCache()
	eventually(t, "cache rebuilt by the sync", func() bool {
		return slices.Contains(h.log.list(), "cache.Wipe") && len(c.Conversations()) > 0
	})
	if !c.Status().Paired || h.secrets.saved() == nil {
		t.Fatal("ClearCache dropped the session")
	}
	if slices.Contains(h.log.list(), "session.Delete") {
		t.Fatal("ClearCache deleted the session")
	}
}

func TestSessionRefreshResaves(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	eventually(t, "first save", func() bool { s, _ := h.secrets.counts(); return s >= 1 })
	h.secrets.mu.Lock()
	h.secrets.saveErr = errors.New("write failed")
	h.secrets.mu.Unlock()
	h.spy.RefreshSession()
	eventually(t, "save-failed banner (R-KC-4)", func() bool { return c.Status().HasBanner(view.BannerSessionSaveFailed) })
	h.secrets.mu.Lock()
	h.secrets.saveErr = session.ErrUnavailable
	h.secrets.mu.Unlock()
	h.spy.RefreshSession()
	eventually(t, "not-saved banner (R-KC-2)", func() bool {
		st := c.Status()
		return st.HasBanner(view.BannerSessionNotSaved) && !st.HasBanner(view.BannerSessionSaveFailed)
	})
	if _, deletes := h.secrets.counts(); deletes != 0 {
		t.Fatal("a failed save deleted the session")
	}
}

func TestBindPhoneMismatchWipes(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	must(t, c.cache().UpsertConversations([]domain.Conversation{{ID: "from-old-phone"}}))
	// Bind the live cache to another phone, then bind again as after a Connect.
	c.mu.Lock()
	st := c.store
	c.mu.Unlock()
	wipesBefore := strings.Count(fmt.Sprint(h.log.list()), "cache.Wipe")
	if err := st.(loggingStore).Store.Wipe(); err != nil {
		t.Fatal(err)
	}
	c.openCache()
	must(t, c.cache().BindPhone("previous-phone"))
	must(t, c.cache().UpsertConversations([]domain.Conversation{{ID: "from-old-phone"}}))
	if !c.bindPhone() {
		t.Fatal("bindPhone failed")
	}
	if strings.Count(fmt.Sprint(h.log.list()), "cache.Wipe") != wipesBefore+1 {
		t.Fatalf("ops %v, want one more wipe", h.log.list())
	}
	convs, err := c.cache().Conversations(10)
	must(t, err)
	for _, conv := range convs {
		if conv.ID == "from-old-phone" {
			t.Fatal("the other phone's data survived")
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A successful Connect must not arm a reconnect timer (code review B1).
func TestSuccessfulConnectArmsNoReconnect(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	c.mu.Lock()
	armed := c.reconnect != nil
	c.mu.Unlock()
	if armed {
		t.Fatal("a reconnect is scheduled after a successful Connect")
	}
	if n := h.spy.connects.Load(); n != 1 {
		t.Fatalf("%d Connect calls, want 1", n)
	}
}

// Fatal sign-out keeps CauseAuth for the "signed out" notice until the
// Connect click; a logout is CauseNone. The unpair banner clears on re-pair.
func TestCauseAndBannerAfterSignOut(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	h.spy.SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, domain.ErrSessionRevoked)
	assertWiped(t, h)
	eventually(t, "CauseAuth kept", func() bool { return c.Status().Cause == domain.CauseAuth })
	h.pair() // the Connect click clears it
	if st := c.Status(); st.Cause != domain.CauseNone || !st.Paired {
		t.Fatalf("after re-pair: %+v", st)
	}

	h.spy.unpairErr = domain.ErrNotConnected
	c.Logout()
	eventually(t, "logged out", func() bool { return !c.Status().Paired })
	if st := c.Status(); st.Cause != domain.CauseNone || !st.HasBanner(view.BannerUnpairFailed) {
		t.Fatalf("after offline logout: %+v", st)
	}
	h.spy.unpairErr = nil
	h.pair()
	if c.Status().HasBanner(view.BannerUnpairFailed) {
		t.Fatal("unpair banner not cleared by a successful pairing")
	}
}

// Close then a late action: no panic, no work started (code review M1).
func TestActionsAfterCloseAreIgnored(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.stop()
	c.Reconnect()
	c.OpenConversation("x")
	c.Logout()
}

// R-KC-5: a session that cannot be deleted is retried once, then reported;
// logging out again retries and clears the banner.
func TestLogoutReportsSessionDeleteFailure(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	h.spy.unpairErr = domain.ErrNotConnected // offline logout
	h.secrets.mu.Lock()
	h.secrets.deleteEr = session.ErrUnavailable
	h.secrets.mu.Unlock()
	c.Logout()
	eventually(t, "banner", func() bool { return c.Status().HasBanner(view.BannerSessionDeleteFailed) })
	if _, deletes := h.secrets.counts(); deletes != 2 {
		t.Fatalf("%d delete attempts, want 2 (one retry)", deletes)
	}
	st := c.Status()
	if !st.HasBanner(view.BannerUnpairFailed) || st.Paired {
		t.Fatalf("status %+v", st)
	}
	h.secrets.mu.Lock()
	h.secrets.deleteEr = nil
	h.secrets.mu.Unlock()
	c.Logout()
	eventually(t, "banner cleared by a good retry", func() bool { return !c.Status().HasBanner(view.BannerSessionDeleteFailed) })
	if h.secrets.saved() != nil {
		t.Fatal("session still saved")
	}
}

// Logout then quit: the final save in Close must never bring the session back.
func TestLogoutThenCloseNeverResaves(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	eventually(t, "saved", func() bool { s, _ := h.secrets.counts(); return s >= 1 })
	savesBefore, _ := h.secrets.counts()
	c.Logout()
	h.stop() // immediately: Close waits for the logout to finish
	saves, deletes := h.secrets.counts()
	if deletes == 0 || saves != savesBefore || h.secrets.saved() != nil {
		t.Fatalf("saves %d→%d, deletes %d, saved=%v: the session came back", savesBefore, saves, deletes, h.secrets.saved() != nil)
	}
}

// Code review M1 (#22): a corrupt session dropped while paired closes the
// disk cache but keeps the file; re-pairing reopens it (no memory banner,
// the cached list is back) instead of failing on the old file lock.
func TestRepairAfterCorruptSessionReopensDiskCache(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	want := len(c.Conversations())
	before := c.cache()
	corrupt := domain.ErrSessionCorrupt
	h.spy.connectErr.Store(&corrupt)
	c.Reconnect()
	eventually(t, "session dropped", func() bool { return !c.Status().Paired })
	if _, err := os.Stat(filepath.Join(h.dir, config.CacheFileName)); err != nil {
		t.Fatal("dropping a corrupt session deleted the cache file")
	}
	h.spy.connectErr.Store(nil)
	block := make(chan struct{})
	h.spy.gate.Store(&block) // keep the sync away: the list must come from the file
	defer close(block)
	updates, err := c.StartPairing(context.Background())
	must(t, err)
	for range updates {
	}
	eventually(t, "re-paired on a NEW disk store", func() bool {
		st := c.Status()
		now, onDisk := c.cache().(loggingStore)
		return st.Paired && onDisk && now != before && !st.HasBanner(view.BannerCacheMemoryOnly)
	})
	eventually(t, "cached list back", func() bool {
		convs, err := c.cache().Conversations(200)
		return err == nil && len(convs) == want
	})
}
