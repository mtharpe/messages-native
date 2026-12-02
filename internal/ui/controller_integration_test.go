package ui

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"messages-native/internal/app"
	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
	"messages-native/internal/session"
)

// These tests run the views over the REAL Controller (internal/app), with
// the fake Messenger, in-memory keychain stand-ins and a temp cache dir, to
// catch contract mismatches the preview backend cannot show.

type memSecrets struct {
	mu   sync.Mutex
	blob []byte
}

func (s *memSecrets) Load() (domain.SessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blob == nil {
		return nil, session.ErrNotFound
	}
	return domain.SessionData(slices.Clone(s.blob)), nil
}

func (s *memSecrets) Save(blob domain.SessionData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blob = slices.Clone(blob)
	return nil
}

func (s *memSecrets) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blob = nil
	return nil
}

func (s *memSecrets) saved() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blob != nil
}

type memKey struct {
	mu  sync.Mutex
	key []byte
}

func (k *memKey) Load() (session.CacheKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key == nil {
		return nil, session.ErrNotFound
	}
	return session.CacheKey(slices.Clone(k.key)), nil
}

func (k *memKey) LoadOrCreate() (session.CacheKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key == nil {
		k.key = make([]byte, session.CacheKeySize)
		if _, err := rand.Read(k.key); err != nil {
			return nil, err
		}
	}
	return session.CacheKey(slices.Clone(k.key)), nil
}

func (k *memKey) Delete() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.key = nil
	return nil
}

type realHarness struct {
	*harness
	ctrl      *app.Controller
	secrets   *memSecrets
	key       *memKey
	cacheDir  string
	messenger atomic.Pointer[fake.Messenger]
}

// realEnv is what survives a restart: keychain stand-ins and the cache dir.
type realEnv struct {
	secrets  *memSecrets
	key      *memKey
	cacheDir string
	// wrap, when set, wraps each new Messenger (to inject behaviour).
	wrap func(*fake.Messenger) domain.Messenger
}

func newRealHarness(t *testing.T) *realHarness {
	t.Helper()
	return launchReal(t, realEnv{secrets: &memSecrets{}, key: &memKey{}, cacheDir: t.TempDir()})
}

// launchReal starts a Controller and a window over env, as one app launch.
func launchReal(t *testing.T, env realEnv) *realHarness {
	return launchRealWithTakeOver(t, env, true)
}

// launchRealWithTakeOver can leave a restored session paused so tests see the
// same first frame as a real relaunch before the user chooses Use here.
func launchRealWithTakeOver(t *testing.T, env realEnv, takeOver bool) *realHarness {
	t.Helper()
	newThemedApp(t)
	rh := &realHarness{secrets: env.secrets, key: env.key, cacheDir: env.cacheDir}
	rh.ctrl = app.New(app.Deps{
		NewMessenger: func(s domain.SessionData) domain.Messenger {
			m := fake.New(fake.Options{Paired: s != nil})
			rh.messenger.Store(m)
			if env.wrap != nil {
				return env.wrap(m)
			}
			return m
		},
		Sessions:  env.secrets,
		CacheKeys: env.key,
		CacheDir:  env.cacheDir,
	})
	rh.ctrl.Start()
	t.Cleanup(func() { _ = rh.ctrl.Close() })
	if st := rh.ctrl.Status(); takeOver && st.Paired && st.State == domain.StateActiveElsewhere {
		rh.ctrl.UseHere() // a relaunch starts paused (ADR §15.3); these tests act on this machine
	}
	q := newUIQueue()
	s := newShell(rh.ctrl, q.run, func() time.Time { return fixedNow })
	w := test.NewTempWindow(t, nil)
	s.attach(w)
	w.Resize(testWindowSize)
	t.Cleanup(s.close)
	rh.harness = &harness{t: t, queue: q, shell: s, window: w}
	return rh
}

func TestRealSavedSessionLaunchOffersUseHere(t *testing.T) {
	env := realEnv{secrets: &memSecrets{}, key: &memKey{}, cacheDir: t.TempDir()}
	first := launchReal(t, env)
	first.queue.drain()
	pairByPaste(t, first.shell.pairing)
	first.waitFor("saved session", first.secrets.saved)
	if err := first.ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	second := launchRealWithTakeOver(t, env, false)
	second.queue.drain()
	if st := second.ctrl.Status(); !st.Paired || st.State != domain.StateActiveElsewhere ||
		st.Cause != domain.CauseStartedPaused {
		t.Fatalf("relaunch status = %+v", st)
	}
	if second.shell.status.useHere.Hidden || second.shell.status.label.Text != view.PausedText ||
		!containsText(visibleTexts(second.window), view.PausedText) {
		t.Fatal("relaunch did not visibly offer Use here")
	}
	if connects, claims := second.messenger.Load().SessionClaims(); connects != 0 || claims != 0 {
		t.Fatalf("relaunch silently connected: connects=%d claims=%d", connects, claims)
	}
	test.Tap(second.shell.status.useHere)
	second.waitFor("ready after Use here", func() bool {
		connects, claims := second.messenger.Load().SessionClaims()
		return connects == 1 && claims == 1 && second.ctrl.Status().State == domain.StateReady
	})
}

// openConv selects a conversation by ID and waits for its messages.
func (rh *realHarness) openConv(convID string) *threadView {
	rh.t.Helper()
	rh.waitFor("the conversation in the list", func() bool {
		if rh.shell.main == nil {
			return false
		}
		for i, c := range rh.shell.main.list.items {
			if c.ID == convID {
				rh.shell.main.list.list.Select(i)
				return true
			}
		}
		return false
	})
	tv := rh.shell.main.thread
	rh.waitFor("thread messages", func() bool { return firstMessageIndex(tv.items) >= 0 })
	return tv
}

// blockingSends makes SendText hang until its context ends, like a send cut
// short by a crash. entered is closed when the first send starts.
type blockingSends struct {
	*fake.Messenger
	entered chan struct{}
	once    sync.Once
}

// offlineUnpair simulates the phone being unreachable during Logout. The
// Controller must still wipe locally and tell the user to remove the device.
type offlineUnpair struct{ domain.Messenger }

func (offlineUnpair) Unpair(context.Context) error { return domain.ErrNotConnected }

func (b *blockingSends) SendText(ctx context.Context, _, _, _ string) error {
	b.once.Do(func() { close(b.entered) })
	<-ctx.Done()
	return ctx.Err()
}

func findMessage(tv *threadView, text string) (domain.Message, bool) {
	for _, it := range tv.items {
		if it.kind == itemMessage && it.msg.Text == text {
			return it.msg, true
		}
	}
	return domain.Message{}, false
}

func TestRealControllerPairSendLogout(t *testing.T) {
	rh := newRealHarness(t)
	rh.queue.drain()
	if rh.shell.pairing == nil {
		t.Fatal("first launch must show the pairing screen")
	}
	pairByPaste(t, rh.shell.pairing)
	rh.waitFor("the list after pairing", func() bool {
		return rh.shell.main != nil && len(rh.shell.main.list.items) > 0 && rh.ctrl.Status().State == domain.StateReady
	})
	// The session is saved asynchronously, on the SessionChanged event.
	rh.waitFor("the session saved after pairing", rh.secrets.saved)

	rh.shell.main.list.list.Select(0)
	tv := rh.shell.main.thread
	rh.waitFor("thread messages", func() bool { return firstMessageIndex(tv.items) >= 0 })
	rh.shell.main.composer.entry.SetText("hello real controller")
	rh.shell.main.composer.submit()
	rh.waitFor("delivered", func() bool {
		m := lastMessage(tv)
		return m.Text == "hello real controller" && m.Status == domain.StatusDelivered
	})

	rh.shell.account.logout.Action()
	rh.shell.confirmer.dialog.Confirm()
	rh.waitFor("pairing after logout", func() bool { return rh.shell.pairing != nil })
	if rh.secrets.saved() {
		t.Fatal("session still in the keychain after logout (R-KC-5)")
	}
	if !rh.shell.pairing.notice.Hidden {
		t.Fatal("a deliberate logout must not say 'You were signed out'")
	}
}

func TestRealControllerOfflineLogoutShowsPhoneRemovalAfterLocalWipe(t *testing.T) {
	env := realEnv{secrets: &memSecrets{}, key: &memKey{}, cacheDir: t.TempDir(),
		wrap: func(m *fake.Messenger) domain.Messenger { return offlineUnpair{Messenger: m} }}
	rh := launchReal(t, env)
	rh.queue.drain()
	pairByPaste(t, rh.shell.pairing)
	rh.waitFor("paired cache", func() bool {
		return rh.secrets.saved() && rh.ctrl.Status().State == domain.StateReady && len(rh.ctrl.Conversations()) > 0
	})
	rh.messenger.Load().SetStateWithCause(domain.StateReconnecting, domain.CauseNetwork, nil)
	rh.waitFor("offline cached view", func() bool {
		return rh.shell.main != nil && rh.shell.status.label.Text == statusOffline && len(rh.shell.main.list.items) > 0
	})
	rh.shell.account.logout.Action()
	if rh.shell.confirmer.dialog == nil {
		t.Fatal("offline logout did not ask for confirmation")
	}
	rh.shell.confirmer.dialog.Confirm()
	rh.waitFor("local logout wipe", func() bool {
		return rh.shell.pairing != nil && !rh.ctrl.Status().Paired && !rh.secrets.saved()
	})
	if _, err := rh.key.Load(); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("cache key survived offline logout: %v", err)
	}
	if exists, err := cache.Exists(rh.cacheDir); err != nil || exists {
		t.Fatalf("cache file survived offline logout: exists=%v err=%v", exists, err)
	}
	if !rh.ctrl.Status().HasBanner(view.BannerUnpairFailed) ||
		!containsText(visibleTexts(rh.window), view.GaiaUnpairFailedText) ||
		!containsText(visibleTexts(rh.window), view.GaiaLoggedOutText) {
		t.Fatal("offline logout did not show phone-device and cookie guidance")
	}
	if !rh.shell.pairing.notice.Hidden {
		t.Fatal("explicit offline logout was presented as a fatal auth error")
	}
}

func TestRealControllerOfflineOutboxKeepsCachedThread(t *testing.T) {
	rh := newRealHarness(t)
	rh.queue.drain()
	pairByPaste(t, rh.shell.pairing)
	rh.waitFor("Ready", func() bool { return rh.ctrl.Status().State == domain.StateReady && len(rh.ctrl.Conversations()) > 0 })
	tv := rh.openConv("conv-1")
	before := messageCount(tv)
	rh.messenger.Load().SetState(domain.StatePhoneOffline, nil)
	rh.waitFor("phone unreachable", func() bool { return rh.shell.status.label.Text == statusPhoneOffline })
	rh.messenger.Load().SetStateWithCause(domain.StateReconnecting, domain.CauseNetwork, nil)
	rh.waitFor("network offline", func() bool { return rh.shell.status.label.Text == statusOffline })
	if messageCount(tv) != before || rh.shell.main.composer.entry.Disabled() {
		t.Fatal("offline state lost the cached thread or disabled composing")
	}
	rh.shell.main.composer.entry.SetText("send after reconnect")
	rh.shell.main.composer.submit()
	rh.waitFor("queued offline", func() bool {
		m, ok := findMessage(tv, "send after reconnect")
		return ok && m.Status == domain.StatusQueued && rh.ctrl.PendingOutbox() == 1
	})
	rh.messenger.Load().SetState(domain.StateReady, nil)
	rh.waitFor("delivered after reconnect", func() bool {
		m, ok := findMessage(tv, "send after reconnect")
		return ok && m.Status == domain.StatusDelivered && rh.ctrl.PendingOutbox() == 0
	})
}

func TestRealControllerFatalAuthNoticeStays(t *testing.T) {
	rh := newRealHarness(t)
	rh.queue.drain()
	pairByPaste(t, rh.shell.pairing)
	rh.waitFor("Ready", func() bool { return rh.shell.main != nil && rh.ctrl.Status().State == domain.StateReady })

	rh.messenger.Load().SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, nil)
	rh.waitFor("re-pair screen", func() bool { return rh.shell.pairing != nil })
	// Let the Controller finish its wipe, then the notice must still be up.
	rh.waitFor("wipe done", func() bool { return !rh.secrets.saved() })
	rh.queue.drain()
	st := rh.ctrl.Status()
	if st.Cause != domain.CauseAuth || rh.shell.pairing.notice.Hidden ||
		rh.shell.pairing.notice.Text != view.GaiaSessionEndedText {
		t.Fatalf("signed-out re-pair notice lost after the wipe (cause %v, text %q)",
			st.Cause, rh.shell.pairing.notice.Text)
	}
	if st.HasBanner(view.BannerUnpairFailed) {
		t.Fatal("unexpected unpair banner")
	}
}

func TestRealControllerAuthRevokeExplainsRetainedCache(t *testing.T) {
	env := realEnv{secrets: &memSecrets{}, key: &memKey{}, cacheDir: t.TempDir()}
	first := launchReal(t, env)
	first.queue.drain()
	pairByPaste(t, first.shell.pairing)
	first.waitFor("saved session and encrypted cache", func() bool {
		exists, err := cache.Exists(env.cacheDir)
		return err == nil && exists && first.secrets.saved() && first.ctrl.Status().State == domain.StateReady
	})
	path := filepath.Join(env.cacheDir, config.CacheFileName)
	if err := first.ctrl.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path) // snapshot after Close flushes the first store
	if err != nil {
		t.Fatal(err)
	}
	if err := env.key.Delete(); err != nil { // simulate a missing legacy key; preserve the old file
		t.Fatal(err)
	}

	second := launchReal(t, env)
	second.waitFor("retained cache with active session", func() bool {
		st := second.ctrl.Status()
		return st.Paired && st.PreservedCache && st.State == domain.StateReady
	})
	second.messenger.Load().SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, domain.ErrSessionRevoked)
	second.waitFor("re-pair screen with retained cache", func() bool {
		st := second.ctrl.Status()
		return second.shell.pairing != nil && !st.Paired && st.PreservedCache
	})
	notice := second.shell.pairing.notice.Text
	if second.shell.pairing.notice.Hidden || !strings.Contains(notice, "older encrypted local cache") ||
		!strings.Contains(notice, "Clear local cache") || strings.Contains(notice, "were erased") {
		t.Fatalf("retained-cache sign-out notice is misleading: %q", notice)
	}
	if !containsText(visibleTexts(second.window), bannerPreservedCache) || second.shell.account.clearCache.Disabled {
		t.Fatal("retained-file banner or explicit Clear local cache path is missing")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("automatic auth revoke changed the retained encrypted file: %v", err)
	}
}

// A send cut short by a crash comes back Unconfirmed at the next launch
// (ADR §11.5): marker and actions shown, a newer message held behind it,
// and Delete releases that message.
func TestRealControllerCrashMidSendIsUnconfirmed(t *testing.T) {
	const convID, lost, after = "conv-1", "lost in the crash", "typed after"
	entered := make(chan struct{})
	env := realEnv{secrets: &memSecrets{}, key: &memKey{}, cacheDir: t.TempDir(),
		wrap: func(m *fake.Messenger) domain.Messenger { return &blockingSends{Messenger: m, entered: entered} }}

	first := launchReal(t, env)
	first.queue.drain()
	pairByPaste(t, first.shell.pairing)
	first.waitFor("the session saved", first.secrets.saved)
	first.openConv(convID)
	first.shell.main.composer.entry.SetText(lost)
	first.shell.main.composer.submit()
	select {
	case <-entered:
	case <-time.After(waitTimeout):
		t.Fatal("the send never started")
	}
	first.shell.close()
	_ = first.ctrl.Close() // the "crash": the send's outcome is never known

	env.wrap = nil
	second := launchReal(t, env)
	tv := second.openConv(convID)
	second.waitFor("the lost send Unconfirmed", func() bool {
		m, ok := findMessage(tv, lost)
		return ok && m.Status == domain.StatusUnconfirmed
	})
	m, _ := findMessage(tv, lost)
	var row *messageRow
	second.waitFor("its row on screen", func() bool {
		row = renderedRowFor(second.window, threadItem{kind: itemMessage, msg: m})
		return row != nil
	})
	if row.actions.Hidden || row.meta.seg.Text != statusTextUnsure {
		t.Fatal("Unconfirmed must show its marker with Resend and Delete")
	}

	second.shell.main.composer.entry.SetText(after)
	second.shell.main.composer.submit()
	second.waitFor("the newer message held", func() bool {
		a, ok := findMessage(tv, after)
		return ok && a.Status == domain.StatusQueued
	})
	tv.drop(m)
	second.waitFor("the held message released and sent", func() bool {
		_, stillThere := findMessage(tv, lost)
		a, ok := findMessage(tv, after)
		return !stillThere && ok && (a.Status == domain.StatusSent || a.Status == domain.StatusDelivered)
	})
}

// A pin made here is a local override sealed in the cache: it survives a
// restart and stays local (docs/architecture.md §12).
func TestRealControllerLocalPinSurvivesRestart(t *testing.T) {
	env := realEnv{secrets: &memSecrets{}, key: &memKey{}, cacheDir: t.TempDir()}
	first := launchReal(t, env)
	first.queue.drain()
	pairByPaste(t, first.shell.pairing)
	first.waitFor("the session saved", first.secrets.saved)
	first.waitFor("the list", func() bool { return first.shell.main != nil && len(first.shell.main.list.items) == 3 })
	target := first.shell.main.list.items[1]
	items := first.shell.main.pinMenuItems(target)
	items[0].Action()
	first.waitFor("pinned", func() bool { _, ok := first.shell.main.pinned.conversation(target.ID); return ok })
	if !first.ctrl.IsLocalPin(target.ID) {
		t.Fatal("a desktop pin must be local")
	}
	first.shell.close()
	_ = first.ctrl.Close()

	second := launchReal(t, env)
	second.waitFor("the pin restored from the cache", func() bool {
		if second.shell.main == nil {
			return false
		}
		_, ok := second.shell.main.pinned.conversation(target.ID)
		return ok
	})
}
