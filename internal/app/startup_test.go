package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
	"messages-native/internal/session"
)

// R-CO-1: unpaired, nothing touches the network until StartPairing.
func TestUnpairedStartTouchesNoNetwork(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	st := c.Status()
	if st.Paired || st.State != domain.StateUnpaired {
		t.Fatalf("status %+v, want unpaired", st)
	}
	h.stop()
	if n := h.spy.connects.Load() + h.spy.pairings.Load() + h.spy.lists.Load(); n != 0 {
		t.Fatalf("%d network calls before consent", n)
	}
}

func TestPairingSavesSessionBindsPhoneAndSyncs(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	if !c.Status().Paired {
		t.Fatal("not paired after success")
	}
	eventually(t, "session saved", func() bool { return len(h.secrets.saved()) > 0 })
	c.mu.Lock()
	phone := c.phoneID
	c.mu.Unlock()
	if phone != fake.PhoneID {
		t.Fatalf("phone %q, want the fake's", phone)
	}
	if err := c.cache().BindPhone("another-phone"); !errors.Is(err, cache.ErrPhoneChanged) {
		t.Fatalf("cache not bound to the paired phone: %v", err)
	}
}

// ADR §11.7: a restart paints the cached list from Start, before any network,
// and auto-connects with the saved session (R-CO-2).
func TestRestartPaintsCachedListBeforeNetwork(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.pair()
	want := len(h.ctrl.Conversations())
	h.stop()

	block := make(chan struct{})
	h.newSpy = func(paired bool) *spyMessenger {
		return &spyMessenger{Messenger: fake.New(fake.Options{Paired: paired}), blockList: block}
	}
	c := h.start()
	defer close(block)
	if st := c.Status(); !st.Paired {
		t.Fatal("restored session not paired on the first read")
	}
	if got := len(c.Conversations()); got != want || want == 0 {
		t.Fatalf("first read shows %d conversations, want the %d cached", got, want)
	}
	if st := c.Status(); st.State != domain.StateActiveElsewhere || st.Cause != domain.CauseStartedPaused {
		t.Fatalf("a restart must start paused, got %v/%v", st.State, st.Cause)
	}
	if h.spy.connects.Load() != 0 {
		t.Fatal("a restart connected by itself (§15.3)")
	}
	c.UseHere()
	eventually(t, "connected on Use here", func() bool {
		connects, claims := h.spy.SessionClaims()
		return connects == 1 && claims == 1
	})
}

func TestSessionErrorsAtStartup(t *testing.T) {
	t.Run("unavailable: banner, nothing deleted", func(t *testing.T) {
		h := newHarness(t)
		h.secrets.loadErr = session.ErrUnavailable
		c := h.start()
		if st := c.Status(); st.Paired || !st.HasBanner(view.BannerSessionNotSaved) {
			t.Fatalf("status %+v", st)
		}
		if _, deletes := h.secrets.counts(); deletes != 0 {
			t.Fatal("session deleted on a transient keyring error (R-KC-3)")
		}
	})
	t.Run("corrupt: deleted, re-pair", func(t *testing.T) {
		h := newHarness(t)
		h.secrets.loadErr = session.ErrCorrupt
		c := h.start()
		if _, deletes := h.secrets.counts(); deletes != 1 || c.Status().Paired {
			t.Fatalf("corrupt session: %d deletes, paired=%v", deletes, c.Status().Paired)
		}
	})
}

// seedCache leaves a paired run's cache.db behind and returns its bytes.
func seedCache(t *testing.T, h *harness) []byte {
	t.Helper()
	h.start()
	h.pair()
	h.stop()
	raw, err := os.ReadFile(filepath.Join(h.dir, config.CacheFileName))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// F7: a locked keyring never wipes the history.
func TestCacheKeyUnavailableIsMemoryModeAndKeepsFile(t *testing.T) {
	h := newHarness(t)
	before := seedCache(t, h)
	h.keys.loadErr = session.ErrUnavailable
	c := h.start()
	if !c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("no memory-mode banner")
	}
	h.stop()
	after, err := os.ReadFile(filepath.Join(h.dir, config.CacheFileName))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("cache.db changed or vanished under a locked keyring (%v)", err)
	}
	if h.keys.deletes != 0 {
		t.Fatal("cache key deleted on a transient keyring error")
	}
}

func TestCacheKeyGoneWithFileIsPreserved(t *testing.T) {
	h := newHarness(t)
	before := seedCache(t, h)
	h.keys.key = nil // the key is definitely gone (the session is kept: paired)
	block := make(chan struct{})
	h.newSpy = func(paired bool) *spyMessenger {
		return &spyMessenger{Messenger: fake.New(fake.Options{Paired: paired}), blockList: block}
	}
	c := h.start() // the sync is blocked: what we see comes from the cache
	defer close(block)
	if !c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("missing key must use memory mode while preserving the file")
	}
	if n := len(c.Conversations()); n != 0 {
		t.Fatalf("%d conversations appeared without the decryption key", n)
	}
	h.stop()
	after, err := os.ReadFile(filepath.Join(h.dir, config.CacheFileName))
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("cache file changed despite missing key")
	}
}

func TestLegacyEncryptedCacheSurvivesMissingBoundKeyAndPairing(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	must(t, c.cache().EnqueueOutbox(domain.OutboxItem{ID: "pending-legacy", TmpID: "pending-legacy", ConvID: "conv-1", Text: "unsent"}))
	h.stop()
	path := filepath.Join(h.dir, config.CacheFileName)
	before, err := os.ReadFile(path)
	must(t, err)
	h.keys.mu.Lock()
	h.keys.key = nil // the machine-bound account cannot see the legacy key
	h.keys.mu.Unlock()
	h.secrets.loadErr = session.ErrForeign // legacy session is not auto-loaded
	c = h.start()
	h.pair()
	if !c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("paired without the bound key but no memory-mode notice")
	}
	if !c.Status().PreservedCache {
		t.Fatal("the unreadable legacy file and unknown outbox were not exposed")
	}
	if pending := c.PendingOutbox(); pending != 0 {
		t.Fatalf("readable outbox count = %d, want 0 (legacy count is unknown)", pending)
	}
	h.spy.SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, domain.ErrSessionRevoked)
	eventually(t, "automatic auth wipe finished", func() bool { return !c.Status().Paired })
	if !c.Status().PreservedCache {
		t.Fatal("auth revoke hid the retained legacy cache")
	}
	h.stop()
	after, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("legacy encrypted cache changed during pairing, auth revoke, or Close")
	}
	h.keys.mu.Lock()
	created := h.keys.key != nil
	h.keys.mu.Unlock()
	if created {
		t.Fatal("created a new bound key while the legacy encrypted cache exists")
	}
}

func TestExplicitClearCacheClearsPreservedCacheStatus(t *testing.T) {
	h := newHarness(t)
	seedCache(t, h)
	h.keys.mu.Lock()
	h.keys.key = nil
	h.keys.mu.Unlock()
	c := h.start()
	if !c.Status().PreservedCache {
		t.Fatal("missing key did not expose preserved cache")
	}
	c.ClearCache()
	eventually(t, "explicit purge cleared the preservation flag", func() bool {
		return !c.Status().PreservedCache
	})
}

func TestUnpairedExplicitClearCachePurgesPreservedFile(t *testing.T) {
	h := newHarness(t)
	seedCache(t, h)
	h.keys.mu.Lock()
	h.keys.key = nil
	h.keys.mu.Unlock()
	c := h.start()
	if !c.Status().PreservedCache {
		t.Fatal("missing key did not expose preserved cache")
	}
	h.spy.SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, domain.ErrSessionRevoked)
	eventually(t, "automatic auth wipe finished", func() bool { return !c.Status().Paired })
	if !c.Status().PreservedCache {
		t.Fatal("auth revoke hid the preserved file before explicit purge")
	}
	c.ClearCache()
	eventually(t, "unpaired explicit purge finished", func() bool {
		_, err := os.Stat(filepath.Join(h.dir, config.CacheFileName))
		return !c.Status().PreservedCache && errors.Is(err, os.ErrNotExist)
	})
	if _, err := os.Stat(filepath.Join(h.dir, config.CacheFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit purge left the preserved file: %v", err)
	}
}

func TestFailedUnpairedPurgeKeepsPreservedCacheNotice(t *testing.T) {
	h := newHarness(t)
	seedCache(t, h)
	h.keys.mu.Lock()
	h.keys.key = nil
	h.keys.mu.Unlock()
	c := h.start()
	h.spy.SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, domain.ErrSessionRevoked)
	eventually(t, "automatic auth wipe finished", func() bool { return !c.Status().Paired })
	if !c.Status().PreservedCache {
		t.Fatal("auth revoke hid the preserved file")
	}
	oldWipeDir := wipeDir
	wipeDir = func(string) error { return errors.New("cannot remove preserved file") }
	t.Cleanup(func() { wipeDir = oldWipeDir })
	done := make(chan struct{}, 1)
	c.Subscribe(func(change view.Change) {
		if change.Kind == view.ConversationsChanged {
			select {
			case done <- struct{}{}:
			default:
			}
		}
	})
	c.ClearCache()
	eventually(t, "failed clear completed", func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	if !c.Status().PreservedCache {
		t.Fatal("failed purge hid the still-retained encrypted file")
	}
}

func TestRestoredLegacyCacheSurvivesDifferentBoundKeyAndPairing(t *testing.T) {
	h := newHarness(t)
	before := seedCache(t, h)
	path := filepath.Join(h.dir, config.CacheFileName)
	h.keys.mu.Lock()
	h.keys.key = bytes.Repeat([]byte{0x5a}, session.CacheKeySize) // a newly created bound key
	boundKey := bytes.Clone(h.keys.key)
	h.keys.mu.Unlock()
	h.secrets.loadErr = session.ErrForeign
	c := h.start()
	h.pair()
	if !c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("mismatched cache key did not use memory mode")
	}
	h.stop()
	after, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("restored legacy cache changed under a different bound key")
	}
	h.keys.mu.Lock()
	keyKept := bytes.Equal(boundKey, h.keys.key)
	deletes := h.keys.deletes
	h.keys.mu.Unlock()
	if !keyKept || deletes != 0 {
		t.Fatalf("bound key was changed: kept=%v deletes=%d", keyKept, deletes)
	}
}

func TestAmbiguousCorruptCacheIsPreserved(t *testing.T) {
	h := newHarness(t)
	before := seedCache(t, h)
	h.openErrs = []error{cache.ErrCorrupt}
	c := h.start()
	if !c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("ambiguous corruption must use memory mode")
	}
	h.stop()
	after, err := os.ReadFile(filepath.Join(h.dir, config.CacheFileName))
	must(t, err)
	if !bytes.Equal(before, after) || h.keys.deletes != 0 {
		t.Fatal("ambiguous corruption destroyed a possibly restored legacy cache")
	}
}

// F10: a second instance or a full disk never wipes.
func TestCacheUnavailableNeverWipes(t *testing.T) {
	h := newHarness(t)
	before := seedCache(t, h)
	h.openErrs = []error{cache.ErrCacheUnavailable}
	c := h.start()
	if !c.Status().HasBanner(view.BannerCacheMemoryOnly) || h.keys.deletes != 0 {
		t.Fatalf("banner=%v key deletes=%d", c.Status().HasBanner(view.BannerCacheMemoryOnly), h.keys.deletes)
	}
	h.stop()
	after, _ := os.ReadFile(filepath.Join(h.dir, config.CacheFileName))
	if !bytes.Equal(before, after) {
		t.Fatal("cache.db changed although the cache was only unavailable")
	}
}

// Security L5: before pairing (consent) the app creates no cache key and
// writes no cache file; pairing creates both; logout leaves neither.
func TestDiskCacheOnlyWhilePaired(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	if _, err := os.Stat(h.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an unpaired launch created the cache directory")
	}
	h.keys.mu.Lock()
	created := h.keys.key != nil
	h.keys.mu.Unlock()
	if created || c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatalf("unpaired launch: key created=%v, memory banner=%v", created, c.Status().HasBanner(view.BannerCacheMemoryOnly))
	}

	h.pair()
	if _, err := os.Stat(filepath.Join(h.dir, config.CacheFileName)); err != nil {
		t.Fatal("pairing did not create the cache file")
	}
	h.keys.mu.Lock()
	created = h.keys.key != nil
	h.keys.mu.Unlock()
	if !created {
		t.Fatal("pairing did not create the cache key")
	}

	c.Logout()
	eventually(t, "logged out", func() bool { return !c.Status().Paired })
	h.stop()
	if _, err := os.Stat(h.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("logout left the cache directory behind")
	}
	h.keys.mu.Lock()
	left := h.keys.key != nil
	h.keys.mu.Unlock()
	if left {
		t.Fatal("logout left a cache key behind")
	}
}
