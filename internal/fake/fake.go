package fake

import (
	"context"
	"strconv"
	"sync"
	"time"

	"messages-native/internal/domain"
)

// eventBufferSize is the capacity of the Events channel.
const eventBufferSize = 256

// sessionBlobValue is the fake session the Messenger hands out once paired.
const sessionBlobValue = "fake-session-v1"

// PhoneID is the paired phone ID of every fake Messenger.
const PhoneID = "fake-phone-1"

// Options configures a fake Messenger. The zero value is an unpaired
// Messenger whose pairing succeeds at once, using the real clock.
type Options struct {
	// Paired starts with a session, as if restored from the keychain.
	Paired bool
	// Now is the clock used for message timestamps. Default: time.Now.
	Now func() time.Time
	// PairingDelay is how long the fake QR stays up before pairing succeeds.
	PairingDelay time.Duration
	// IncomingEvery, when > 0, delivers a fake incoming message at that
	// interval while connected (for UI work). Tests use Receive instead.
	IncomingEvery time.Duration
}

// Messenger is an in-memory domain.Messenger with test controls
// (SetState, RefreshSession, Receive, FailNextSend).
type Messenger struct {
	opts Options

	mu            sync.Mutex
	state         domain.ConnState
	paired        bool
	conversations map[string]*domain.Conversation
	messages      map[string][]domain.Message
	nextID        int
	failNextSend  error
	closed        bool
	thumbs        map[string][]byte // the phone's contact photos (thumbnails.go)

	// Google-account pairing (gaia.go).
	gaiaAttempts int
	gaiaOutcome  error
	gaiaSession  bool
	gaiaUnpairs  int

	// Several machines (takeover.go).
	paused       bool // displaced or take-over failed: only UseHere connects
	failTakeOver bool
	connects     int // Connect calls plus take-overs
	claims       int // session claims (SetActiveSession, explicit or after connect)

	events   chan domain.Event
	emitMu   sync.Mutex
	done     chan struct{}
	closeOne sync.Once
	workers  sync.WaitGroup
}

var _ domain.Messenger = (*Messenger)(nil)

// New returns a fake Messenger seeded with three conversations.
func New(opts Options) *Messenger {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	m := &Messenger{
		opts:   opts,
		state:  domain.StateUnpaired,
		paired: opts.Paired,
		events: make(chan domain.Event, eventBufferSize),
		done:   make(chan struct{}),
	}
	m.conversations, m.messages = seed(opts.Now())
	if opts.IncomingEvery > 0 {
		m.workers.Add(1)
		go m.deliverIncomingLoop(opts.IncomingEvery)
	}
	return m
}

// Events returns the event channel; Close closes it.
func (m *Messenger) Events() <-chan domain.Event { return m.events }

// Close stops background work and closes Events. It is idempotent.
func (m *Messenger) Close() error {
	m.closeOne.Do(func() {
		m.mu.Lock()
		m.closed = true
		m.mu.Unlock()
		close(m.done) // unblocks a pending emit and the background loops
		m.workers.Wait()
		m.emitMu.Lock()
		close(m.events)
		m.emitMu.Unlock()
	})
	return nil
}

// emit delivers events in order, waiting while the buffer is full. Call it
// without holding mu, so other goroutines can still call the Messenger while
// it waits. The goroutine draining Events must not call the Messenger itself
// (see domain.Messenger): with a full buffer it would wait on itself.
func (m *Messenger) emit(events ...domain.Event) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()
	for _, ev := range events {
		select {
		case <-m.done:
			return
		default:
		}
		select {
		case m.events <- ev:
		case <-m.done:
			return
		}
	}
}

// guard is the common precondition check. Call it with mu held.
func (m *Messenger) guard(ctx context.Context) error {
	if m.closed {
		return domain.ErrClosed
	}
	return ctx.Err()
}

// isConnected reports whether queries and sends are allowed. Call with mu held.
func (m *Messenger) isConnected() bool {
	switch m.state {
	case domain.StateReady, domain.StateReconnecting, domain.StatePhoneOffline, domain.StateTakingOver:
		return true // paused (ActiveElsewhere) is disconnected (§15.2)
	default:
		return false
	}
}

// newID returns a unique ID with the given prefix. Call with mu held.
func (m *Messenger) newID(prefix string) string {
	m.nextID++
	return prefix + strconv.Itoa(m.nextID)
}
