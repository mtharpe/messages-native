package app

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
	"messages-native/internal/session"
)

// opLog records the order of destructive operations across fakes.
type opLog struct {
	mu  sync.Mutex
	ops []string
}

func (l *opLog) add(op string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ops = append(l.ops, op)
}

func (l *opLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.ops)
}

// memSecrets is a SecretStore with error injection.
type memSecrets struct {
	mu                         sync.Mutex
	blob                       []byte
	loadErr, saveErr, deleteEr error
	saves, deletes             int
	log                        *opLog
	onSave                     func() // test hook, run on each Save under s.mu
}

func (s *memSecrets) Load() (domain.SessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return nil, s.loadErr
	}
	if s.blob == nil {
		return nil, session.ErrNotFound
	}
	return domain.SessionData(slices.Clone(s.blob)), nil
}

func (s *memSecrets) Save(blob domain.SessionData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves++
	if s.onSave != nil {
		s.onSave()
	}
	if s.saveErr != nil {
		return s.saveErr
	}
	s.blob = slices.Clone(blob)
	return nil
}

func (s *memSecrets) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletes++
	s.log.add("session.Delete")
	if s.deleteEr != nil {
		return s.deleteEr
	}
	s.blob = nil
	return nil
}

func (s *memSecrets) saved() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.blob)
}

func (s *memSecrets) counts() (saves, deletes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves, s.deletes
}

// memKeys is a CacheKeyStore with error injection.
type memKeys struct {
	mu                 sync.Mutex
	key                []byte
	loadErr, deleteErr error
	deletes            int
	log                *opLog
}

func (k *memKeys) Load() (session.CacheKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.loadErr != nil {
		return nil, k.loadErr
	}
	if k.key == nil {
		return nil, session.ErrNotFound
	}
	return session.CacheKey(slices.Clone(k.key)), nil
}

func (k *memKeys) LoadOrCreate() (session.CacheKey, error) {
	if key, err := k.Load(); err == nil || !isNotFound(err) {
		return key, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.key = make([]byte, session.CacheKeySize)
	_, _ = rand.Read(k.key)
	return session.CacheKey(slices.Clone(k.key)), nil
}

func isNotFound(err error) bool { return err == session.ErrNotFound }

func (k *memKeys) Delete() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.deletes++
	k.log.add("cacheKey.Delete")
	if k.deleteErr != nil {
		return k.deleteErr
	}
	k.key = nil
	return nil
}

// spyMessenger wraps the fake to count network calls and inject failures.
type spyMessenger struct {
	*fake.Messenger
	connects, pairings, lists atomic.Int32
	unpairErr                 error
	blockList                 chan struct{}                 // ListConversations waits on it when set
	sendHook                  atomic.Pointer[error]         // when set, SendText returns it without sending
	gate                      atomic.Pointer[chan struct{}] // like blockList, switchable at runtime
	connectErr                atomic.Pointer[error]         // when set, Connect returns it
	thumbs                    atomic.Pointer[thumbsFunc]    // answers ParticipantThumbnails
	thumbMu                   sync.Mutex
	thumbCalls                [][]string // the IDs of every ParticipantThumbnails call
	thumbInFlight, thumbPeak  int
	gaiaMu                    sync.Mutex
	gaiaSeen                  []map[string]string // a copy of the cookies of each StartGaiaPairing
	closed                    atomic.Bool         // Close was called
	closedBlob                []byte              // optional final SessionBlob after Close
	pairedBlob                []byte              // optional SessionBlob while paired (a Gaia session with its jar)
	sends                     atomic.Int32        // SendText calls
}

// StartGaiaPairing records the cookies it was given (fake values only), then
// runs the fake's Gaia flow.
func (m *spyMessenger) StartGaiaPairing(ctx context.Context, cookies domain.GoogleCookies) (<-chan domain.PairingUpdate, error) {
	m.gaiaMu.Lock()
	m.gaiaSeen = append(m.gaiaSeen, maps.Clone(cookies.Reveal()))
	m.gaiaMu.Unlock()
	return m.Messenger.StartGaiaPairing(ctx, cookies)
}

func (m *spyMessenger) gaiaCalls() []map[string]string {
	m.gaiaMu.Lock()
	defer m.gaiaMu.Unlock()
	return slices.Clone(m.gaiaSeen)
}

// Close records the call, then closes the fake.
func (m *spyMessenger) Close() error {
	m.closed.Store(true)
	return m.Messenger.Close()
}

func (m *spyMessenger) SessionBlob() (domain.SessionData, error) {
	if m.closed.Load() && m.closedBlob != nil {
		return slices.Clone(m.closedBlob), nil
	}
	blob, err := m.Messenger.SessionBlob()
	if err == nil && m.pairedBlob != nil {
		return slices.Clone(m.pairedBlob), nil
	}
	return blob, err
}

// thumbsFunc scripts the phone's contact photos for one call.
type thumbsFunc func(ctx context.Context, ids []string) (map[string][]byte, error)

// ParticipantThumbnails is the #21 port (avatar_port.go): it records the
// call and the concurrency, then answers with the script (none: no photos).
func (m *spyMessenger) ParticipantThumbnails(ctx context.Context, ids []string) (map[string][]byte, error) {
	m.thumbMu.Lock()
	m.thumbCalls = append(m.thumbCalls, slices.Clone(ids))
	m.thumbInFlight++
	m.thumbPeak = max(m.thumbPeak, m.thumbInFlight)
	m.thumbMu.Unlock()
	defer func() {
		m.thumbMu.Lock()
		m.thumbInFlight--
		m.thumbMu.Unlock()
	}()
	if f := m.thumbs.Load(); f != nil {
		return (*f)(ctx, ids)
	}
	return map[string][]byte{}, nil
}

func (m *spyMessenger) answerThumbs(f thumbsFunc) { m.thumbs.Store(&f) }

func (m *spyMessenger) thumbHistory() (calls [][]string, peak int) {
	m.thumbMu.Lock()
	defer m.thumbMu.Unlock()
	return slices.Clone(m.thumbCalls), m.thumbPeak
}

func (m *spyMessenger) SendText(ctx context.Context, convID, tmpID, text string) error {
	m.sends.Add(1)
	if p := m.sendHook.Load(); p != nil {
		return *p
	}
	return m.Messenger.SendText(ctx, convID, tmpID, text)
}

func (m *spyMessenger) failSends(err error) { m.sendHook.Store(&err) }

func (m *spyMessenger) gateCh() chan struct{} {
	if p := m.gate.Load(); p != nil {
		return *p
	}
	return nil
}

func (m *spyMessenger) Connect(ctx context.Context) error {
	m.connects.Add(1)
	if p := m.connectErr.Load(); p != nil {
		return *p
	}
	return m.Messenger.Connect(ctx)
}

func (m *spyMessenger) StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error) {
	m.pairings.Add(1)
	return m.Messenger.StartPairing(ctx)
}

func (m *spyMessenger) ListConversations(ctx context.Context, limit int) ([]domain.Conversation, error) {
	m.lists.Add(1)
	for _, ch := range []chan struct{}{m.blockList, m.gateCh()} {
		if ch == nil {
			continue
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return m.Messenger.ListConversations(ctx, limit)
}

func (m *spyMessenger) Unpair(ctx context.Context) error {
	if m.unpairErr != nil {
		return m.unpairErr
	}
	return m.Messenger.Unpair(ctx)
}

// loggingStore records Wipe in the shared log.
type loggingStore struct {
	cache.Store
	log *opLog
}

func (s loggingStore) Wipe() error {
	s.log.add("cache.Wipe")
	return s.Store.Wipe()
}

// harness is one app run: shared keyrings and cache dir survive restarts.
type harness struct {
	t        *testing.T
	dir      string
	log      *opLog
	secrets  *memSecrets
	keys     *memKeys
	spy      *spyMessenger
	ctrl     *Controller
	newSpy   func(paired bool) *spyMessenger
	changes  atomic.Int32
	openErrs []error // Open results to return first, in order
	// wrapStore, when set, wraps each disk store the Controller opens.
	wrapStore func(cache.Store) cache.Store
	offset    atomic.Int64 // the Controller's clock runs this far from the real one
}

// advance moves the Controller's clock (negative: the clock moved back).
func (h *harness) advance(d time.Duration) { h.offset.Add(int64(d)) }

func newHarness(t *testing.T) *harness {
	log := &opLog{}
	h := &harness{t: t, dir: t.TempDir() + "/cache", log: log, secrets: &memSecrets{log: log}, keys: &memKeys{log: log}}
	h.newSpy = func(paired bool) *spyMessenger {
		return &spyMessenger{Messenger: fake.New(fake.Options{Paired: paired})}
	}
	return h
}

// start builds and starts a Controller, as main does.
func (h *harness) start() *Controller {
	h.t.Helper()
	ctrl := New(Deps{
		NewMessenger: func(s domain.SessionData) domain.Messenger {
			h.spy = h.newSpy(s != nil)
			return h.spy
		},
		Sessions:  h.secrets,
		CacheKeys: h.keys,
		CacheDir:  h.dir,
		Now:       func() time.Time { return time.Now().Add(time.Duration(h.offset.Load())) },
		OpenCache: func(dir string, key []byte) (cache.Store, error) {
			if len(h.openErrs) > 0 {
				err := h.openErrs[0]
				h.openErrs = h.openErrs[1:]
				return nil, err
			}
			s, err := cache.Open(dir, key)
			if err != nil {
				return nil, err
			}
			var st cache.Store = loggingStore{Store: s, log: h.log}
			if h.wrapStore != nil {
				st = h.wrapStore(st)
			}
			return st, nil
		},
	})
	ctrl.Subscribe(func(view.Change) { h.changes.Add(1) })
	ctrl.Start()
	h.ctrl = ctrl
	h.t.Cleanup(func() { _ = ctrl.Close() })
	return ctrl
}

// stop closes the running Controller (a quit).
func (h *harness) stop() {
	h.t.Helper()
	if err := h.ctrl.Close(); err != nil {
		h.t.Fatal(err)
	}
}

// eventually polls cond for up to eventuallyTimeout (generous: -race under a
// loaded CI box is slow; a passing test returns at once).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(eventuallyTimeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}

// pair runs the pairing flow to the end and waits for Ready.
func (h *harness) pair() {
	h.t.Helper()
	updates, err := h.ctrl.StartPairing(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	var steps []domain.PairingStep
	for u := range updates {
		steps = append(steps, u.Step)
	}
	if len(steps) != 2 || steps[0] != domain.PairingQR || steps[1] != domain.PairingSucceeded {
		h.t.Fatalf("pairing steps %v", steps)
	}
	h.waitReady()
}

func (h *harness) waitReady() {
	h.t.Helper()
	eventually(h.t, "Ready and synced", func() bool {
		return h.ctrl.Status().State == domain.StateReady && len(h.ctrl.Conversations()) > 0
	})
}

func firstConv(t *testing.T, c *Controller) string {
	t.Helper()
	convs := c.Conversations()
	if len(convs) == 0 {
		t.Fatal("no conversation")
	}
	return convs[0].ID
}

const eventuallyTimeout = 10 * time.Second
