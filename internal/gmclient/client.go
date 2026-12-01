package gmclient

import (
	"context"
	"crypto/sha256"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Options configures a Client. The zero value is an unpaired client that
// logs nothing.
type Options struct {
	// Session is the blob restored from the keychain (nil: unpaired). It is
	// only parsed when Connect or Unpair needs it.
	Session domain.SessionData
	// Log receives gmclient's own logs: states and error classes, IDs
	// redacted, never content (R-LG-2). Default: no logs.
	Log *zerolog.Logger
	// LibgmDebug sends libgm's logs to LibgmLogOutput, capped at Info and
	// reduced to level, time and message (R-LG-1). Off by default.
	LibgmDebug     bool
	LibgmLogOutput io.Writer
}

// timing holds the clock and the protocol delays, replaced in tests.
type timing struct {
	now         func() time.Time
	after       func(time.Duration) <-chan time.Time
	qrLifetime  time.Duration
	settleDelay time.Duration
	cookieCheck time.Duration
	takeOver    time.Duration
}

var realTiming = timing{
	now: time.Now, after: time.After, qrLifetime: qrLifetime,
	settleDelay: pairSettleDelay, cookieCheck: config.CookieCheckInterval,
	takeOver: config.TakeOverTimeout,
}

// Client implements domain.Messenger over the Google Messages web protocol.
// It is the only code that talks to libgm. It never touches the keychain:
// the app saves SessionBlob on every SessionChanged event.
type Client struct {
	log      zerolog.Logger
	libgmLog zerolog.Logger
	newProto protocolFactory
	timing   timing

	mu          sync.Mutex
	state       domain.ConnState
	session     []byte
	jarSum      *[sha256.Size]byte // digest of session's cookie jar; nil = not computed yet
	pairedAt    time.Time
	proto       protocol           // the live connection or pairing attempt
	generation  uint64             // events of an older protocol instance are dropped
	stopConn    context.CancelFunc // ends the live connection's long poll
	connected   bool
	connecting  bool
	pairing     *pairingRun
	paused      bool   // displaced or take-over failed: only UseHere connects (R-MM-3)
	takingOver  uint64 // generation of the take-over awaiting confirmation; 0 = none
	closed      bool
	lifetime    context.Context
	endLifetime context.CancelFunc

	routing  *routing
	statuses *statusTracker
	queue    *eventQueue
	watchdog *watchdog

	events    chan domain.Event
	emitMu    sync.Mutex
	done      chan struct{}
	closeOnce sync.Once
	workers   sync.WaitGroup
}

var _ domain.Messenger = (*Client)(nil)

// New returns a Client. It opens no connection and creates no libgm client:
// nothing reaches the network before StartPairing or Connect (R-CO-1).
func New(opts Options) *Client {
	return newClient(opts, newLibgmProtocol, realTiming)
}

func newClient(opts Options, factory protocolFactory, t timing) *Client {
	log := zerolog.Nop()
	if opts.Log != nil {
		log = opts.Log.With().Str("component", "gmclient").Logger()
	}
	lifetime, end := context.WithCancel(context.Background())
	c := &Client{
		log:         log,
		libgmLog:    newLibgmLogger(opts.LibgmDebug, opts.LibgmLogOutput),
		newProto:    factory,
		timing:      t,
		state:       domain.StateUnpaired,
		lifetime:    lifetime,
		endLifetime: end,
		routing:     newRouting(),
		statuses:    newStatusTracker(),
		queue:       newEventQueue(func(size int) { log.Warn().Int("backlog", size).Msg("event backlog") }),
		events:      make(chan domain.Event, eventBufferSize),
		done:        make(chan struct{}),
	}
	if len(opts.Session) > 0 {
		c.session = append([]byte(nil), opts.Session...)
	}
	c.watchdog = newWatchdog(c)
	c.workers.Add(2)
	go c.dispatchLoop()
	go c.watchdog.loop()
	return c
}

// Events returns the event channel; Close closes it.
func (c *Client) Events() <-chan domain.Event { return c.events }

// SessionBlob returns a copy of the current session for the keychain. It
// still answers after Close, so the app can save the session Close brought up
// to date (rotated Google cookies, R-GA-6).
func (c *Client) SessionBlob() (domain.SessionData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == nil {
		return nil, domain.ErrNotPaired
	}
	return domain.SessionData(append([]byte(nil), c.session...)), nil
}

// Close disconnects, stops background work and closes Events. Idempotent.
// It first folds the live cookie jar into the session (R-GA-6, clean
// shutdown); SessionBlob then returns it.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		live, generation := c.proto, c.generation
		connected := c.connected
		c.mu.Unlock()
		if connected && live != nil {
			c.saveRotatedJar(live, generation)
		}
		c.mu.Lock()
		c.closed = true
		live = c.dropConnection()
		if c.pairing != nil {
			c.pairing.cancel()
		}
		c.mu.Unlock()
		c.endLifetime()
		close(c.done)
		if live != nil {
			live.Disconnect()
		}
		c.workers.Wait()
		c.emitMu.Lock()
		close(c.events)
		c.emitMu.Unlock()
	})
	return nil
}

// emit delivers events in order, waiting while the buffer is full. Never
// call it with mu held.
func (c *Client) emit(events ...domain.Event) {
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	for _, ev := range events {
		select {
		case <-c.done:
			return
		default:
		}
		select {
		case c.events <- ev:
		case <-c.done:
			return
		}
	}
}

// setState changes the state and emits it when it changed. cause is
// derived from err (nil: CauseNone).
func (c *Client) setState(state domain.ConnState, err error) {
	c.setStateCause(state, causeOf(err), err)
}

func (c *Client) setStateCause(state domain.ConnState, cause domain.ConnCause, err error) {
	c.mu.Lock()
	changed := c.state != state
	c.state = state
	c.mu.Unlock()
	if changed {
		c.log.Info().Stringer("state", state).Stringer("cause", cause).Msg("connection state")
		c.emit(domain.ConnStateChanged{State: state, Cause: cause, Err: err})
	}
}

// guard is the common precondition check. Call it with mu held.
func (c *Client) guard(ctx context.Context) error {
	if c.closed {
		return domain.ErrClosed
	}
	return ctx.Err()
}

// liveProtocol returns the connected protocol, or why there is none.
func (c *Client) liveProtocol(ctx context.Context) (protocol, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.guard(ctx); err != nil {
		return nil, err
	}
	if !c.connected || c.proto == nil {
		return nil, domain.ErrNotConnected
	}
	return c.proto, nil
}

// protoRef lets a handler reach the protocol instance it belongs to, which
// is only built after the handler.
type protoRef struct{ value atomic.Value }

func (r *protoRef) set(p protocol) { r.value.Store(&p) }

func (r *protoRef) get() protocol {
	if p, ok := r.value.Load().(*protocol); ok {
		return *p
	}
	return nil
}

// sessionSnapshot carries a session marshalled inside libgm's handler.
type sessionSnapshot struct {
	data []byte
	err  error
}

// handlerFor returns the libgm event handler of one protocol instance. It
// only queues the event: libgm calls it synchronously and it must not block.
// A token refresh is the exception: the session is marshalled right here,
// on libgm's goroutine, before libgm can write AuthData again.
func (c *Client) handlerFor(generation uint64, ref *protoRef) func(any) {
	return func(evt any) {
		if _, ok := evt.(*events.AuthTokenRefreshed); ok {
			if proto := ref.get(); proto != nil {
				data, err := proto.MarshalSession()
				evt = sessionSnapshot{data: data, err: err}
			}
		}
		c.queue.push(generation, evt)
	}
}

// dropConnection forgets the live protocol. Call with mu held; the caller
// disconnects the returned protocol after unlocking.
func (c *Client) dropConnection() protocol {
	live := c.proto
	if c.stopConn != nil {
		c.stopConn()
		c.stopConn = nil
	}
	c.proto, c.connected = nil, false
	c.generation++
	return live
}
