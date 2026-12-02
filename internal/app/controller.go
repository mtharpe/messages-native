package app

import (
	"context"
	"slices"
	"sync"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/store"
)

// Controller drives the app: it owns the connection state machine, routes
// Messenger events into the cache and the RAM window, and implements
// view.Backend for the UI. It never logs (R-LG-2): Status carries no error
// text and the QR code only passes through to the pairing screen.
//
// Threading: Events are drained by one goroutine that only writes the cache
// and the window; every Messenger call runs on a worker goroutine (never the
// one draining Events, see domain.Messenger). Snapshots read the window only.
type Controller struct {
	deps      Deps
	messenger domain.Messenger
	window    *store.Window

	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	mu               sync.Mutex
	status           view.Status
	store            cache.Store
	cacheDir         string
	openConv         string
	phoneID          string // the paired phone, also each outbox item's PairingHash
	loggingOut       bool
	connecting       bool
	backoff          time.Duration
	reconnect        *time.Timer
	listeners        map[int]view.Listener
	nextListen       int
	pending          map[string]bool // outbox tmp IDs, see outbox_count.go
	idleMu           sync.Mutex      // guards activeAt and released, see idle.go
	activeAt         time.Time
	released         bool
	pins             map[string]cache.PinOverride // local pin overrides, see pins.go
	closing          bool                         // set under mu by Close; goWork then refuses
	loopDone         chan struct{}                // closed when the event loop has drained Events
	saveMu           sync.Mutex                   // serialises session saves
	sessionChangeSeq uint64                       // SessionChanged events seen by the loop
	savedSessionSeq  uint64                       // latest change confirmed in keychain
	draining         bool                         // an outbox drain is running
	retries          map[string]int               // refused sends per tmp ID (this launch)
	lane             []func()                     // outbox jobs in order, see lane.go
	grace            time.Duration                // wait before resolving a timed-out send
	unknownSince     map[string]time.Time         // timed-out sends of this launch, see inGrace
	laneRunning      bool
	av               *avatarState // contact photos, see avatars.go (own lock: av.mu, then mu)
	gaia             *gaiaState   // held cookies between pairing attempts, see gaia_pairing.go (own lock)
	// beforeAvatarPut is a test seam (nil in production): it runs between
	// the generation check and the cache write of a phone answer.
	beforeAvatarPut func()
	// afterAvatarReset is a test seam (nil in production): it runs in
	// wipeCache after the first photo reset, before the store is wiped.
	afterAvatarReset func()
	// beforeGaiaEnd is a test seam (nil in production): it runs in a pairing
	// worker after its last update went out, before the attempt is marked over.
	beforeGaiaEnd func()
	// afterConnStateLocked is a test seam for work queued during a state
	// transition. It runs with mu held, after state and timer change together.
	afterConnStateLocked func()
	// beforeEvent lets tests hold an event before Close drains it.
	beforeEvent func(domain.Event)
	// beforeSendEnqueueLocked is a test seam for a pause queued during Send.
	beforeSendEnqueueLocked func()
}

var _ view.Backend = (*Controller)(nil)

// New returns a Controller; call Start before handing it to the UI.
func New(deps Deps) *Controller {
	ctx, cancel := context.WithCancel(context.Background())
	deps = deps.withDefaults()
	return &Controller{
		deps:         deps,
		window:       store.New(),
		ctx:          ctx,
		cancel:       cancel,
		listeners:    map[int]view.Listener{},
		pending:      map[string]bool{},
		retries:      map[string]int{},
		activeAt:     deps.Now(), // same clock as touch: no release during the first paint
		grace:        config.UnknownOutcomeGrace,
		unknownSince: map[string]time.Time{},
		av:           newAvatarState(),
		gaia:         &gaiaState{},
	}
}

// Status implements view.Backend.
func (c *Controller) Status() view.Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.status
	s.Banners = slices.Clone(s.Banners)
	return s
}

// Conversations implements view.Backend.
func (c *Controller) Conversations() []domain.Conversation { return c.window.Conversations() }

// Thread implements view.Backend.
func (c *Controller) Thread(convID string) view.ThreadWindow {
	t := c.window.Thread(convID)
	return view.ThreadWindow{Messages: t.Messages, HasOlder: t.HasOlder, HasNewer: t.HasNewer, Loading: t.Loading}
}

// Subscribe implements view.Backend.
func (c *Controller) Subscribe(l view.Listener) (unsubscribe func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextListen
	c.nextListen++
	c.listeners[id] = l
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.listeners, id)
	}
}

// notify calls every listener outside the lock (listeners must not block).
// Every change also counts as activity for the idle memory release.
func (c *Controller) notify(changes ...view.Change) {
	c.touch()
	c.mu.Lock()
	ls := make([]view.Listener, 0, len(c.listeners))
	for _, l := range c.listeners {
		ls = append(ls, l)
	}
	c.mu.Unlock()
	for _, ch := range changes {
		for _, l := range ls {
			l(ch)
		}
	}
}

func threadChanged(convID string) view.Change {
	return view.Change{Kind: view.ThreadChanged, ConvID: convID}
}

var (
	statusChanged = view.Change{Kind: view.StatusChanged}
	listChanged   = view.Change{Kind: view.ConversationsChanged}
)

// cache returns the current cache store (it is swapped by a wipe).
func (c *Controller) cache() cache.Store {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.store
}

// goWork runs fn on its own goroutine, tracked for Close. Once Close has
// started it refuses new work, so work.Add never races work.Wait.
func (c *Controller) goWork(fn func()) bool {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return false
	}
	c.work.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.work.Done()
		fn()
	}()
	return true
}

// requestCtx bounds one phone request and ends with the Controller.
func (c *Controller) requestCtx(timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.ctx, timeout)
}

// Close stops the Controller. Order: refuse new work and cancel requests,
// drop held pairing cookies, let running work finish (a logout completes),
// close the Messenger, which folds the live Google cookie jar into the
// session and ends the event loop, then save the session one last time (a
// token refresh or cookie rotation just before quit is never lost, R-KC-4,
// R-GA-6; SessionBlob still answers after Close), and finally the cache.
func (c *Controller) Close() error {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return nil
	}
	c.closing = true
	c.cancel()
	if c.reconnect != nil {
		c.reconnect.Stop()
	}
	c.mu.Unlock()
	c.CancelGaiaPairing() // the held cookies go with the window
	c.work.Wait()
	if c.messenger == nil {
		return nil
	}
	err := c.messenger.Close() // closes Events
	if c.loopDone != nil {
		<-c.loopDone
	}
	// After Close: it folded the live Google cookie jar into the session, and
	// SessionBlob still answers (R-GA-6, clean shutdown). One save, the whole jar.
	c.mu.Lock()
	saveFinal := c.status.Paired && (c.status.State != domain.StateActiveElsewhere || c.sessionChangeSeq > c.savedSessionSeq)
	c.mu.Unlock()
	if saveFinal { // a queued SessionChanged may have been refused after closing
		c.saveSession()
	}
	if s := c.cache(); s != nil {
		_ = s.Close()
	}
	return err
}
