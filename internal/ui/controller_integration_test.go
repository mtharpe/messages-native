package ui

import (
	"crypto/rand"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"messages-native/internal/app"
	"messages-native/internal/app/view"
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
	messenger atomic.Pointer[fake.Messenger]
}

func newRealHarness(t *testing.T) *realHarness {
	t.Helper()
	newThemedApp(t)
	rh := &realHarness{secrets: &memSecrets{}}
	rh.ctrl = app.New(app.Deps{
		NewMessenger: func(s domain.SessionData) domain.Messenger {
			m := fake.New(fake.Options{Paired: s != nil})
			rh.messenger.Store(m)
			return m
		},
		Sessions:  rh.secrets,
		CacheKeys: &memKey{},
		CacheDir:  t.TempDir(),
	})
	rh.ctrl.Start()
	t.Cleanup(func() { _ = rh.ctrl.Close() })
	q := newUIQueue()
	s := newShell(rh.ctrl, q.run, func() time.Time { return fixedNow })
	w := test.NewTempWindow(t, nil)
	s.attach(w)
	w.Resize(testWindowSize)
	t.Cleanup(s.close)
	rh.harness = &harness{t: t, queue: q, shell: s, window: w}
	return rh
}

func TestRealControllerPairSendLogout(t *testing.T) {
	rh := newRealHarness(t)
	rh.queue.drain()
	if rh.shell.pairing == nil {
		t.Fatal("first launch must show the pairing screen")
	}
	test.Tap(rh.shell.pairing.connect)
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
	rh.shell.account.confirm.Confirm()
	rh.waitFor("pairing after logout", func() bool { return rh.shell.pairing != nil })
	if rh.secrets.saved() {
		t.Fatal("session still in the keychain after logout (R-KC-5)")
	}
	if !rh.shell.pairing.notice.Hidden {
		t.Fatal("a deliberate logout must not say 'You were signed out'")
	}
}

func TestRealControllerFatalAuthNoticeStays(t *testing.T) {
	rh := newRealHarness(t)
	rh.queue.drain()
	test.Tap(rh.shell.pairing.connect)
	rh.waitFor("Ready", func() bool { return rh.shell.main != nil && rh.ctrl.Status().State == domain.StateReady })

	rh.messenger.Load().SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, nil)
	rh.waitFor("re-pair screen", func() bool { return rh.shell.pairing != nil })
	// Let the Controller finish its wipe, then the notice must still be up.
	rh.waitFor("wipe done", func() bool { return !rh.secrets.saved() })
	rh.queue.drain()
	st := rh.ctrl.Status()
	if st.Cause != domain.CauseAuth || rh.shell.pairing.notice.Hidden {
		t.Fatalf("signed-out notice lost after the wipe (cause %v)", st.Cause)
	}
	if st.HasBanner(view.BannerUnpairFailed) {
		t.Fatal("unexpected unpair banner")
	}
}
