package preview

import (
	"context"
	"sync"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

// Paging constants, matching ADR §11.7 (50-message pages, ≤ 200 in RAM).
const (
	pageSize  = 50
	windowCap = 200
	listLimit = 200
)

// queryTimeout bounds each call into the fake.
const queryTimeout = 5 * time.Second

// Options configures the preview.
type Options struct {
	// Paired starts with a session, as if restored from the keychain.
	Paired bool
	// StartPaused simulates a saved session at launch: no automatic Connect.
	StartPaused bool
	// HistoryPerConv adds that many synthetic older messages to each thread,
	// to exercise paging and the virtualised list.
	HistoryPerConv int
	// PairingDelay is how long the fake emoji waits before pairing succeeds.
	PairingDelay time.Duration
	// IncomingEvery, when > 0, makes the fake deliver messages periodically.
	IncomingEvery time.Duration
	// Now is the clock. Default: time.Now.
	Now func() time.Time
	// ExtraConversations adds that many fictional conversations (no
	// messages) to the list, so the pinned header can show up to six.
	ExtraConversations int
	// Pins pins the first Pins conversations (in list order at first sync).
	Pins int
	// Photos gives 1:1 conversations generated contact photos (#21); one in
	// noPhotoEvery, and every group, has "no photo".
	Photos bool
	// PhotoDelay is how long a photo takes to "arrive" after the first ask.
	PhotoDelay time.Duration
}

// Backend implements view.Backend over a fake.Messenger.
type Backend struct {
	opts Options
	fake *fake.Messenger

	mu        sync.Mutex
	status    view.Status
	convs     []domain.Conversation
	history   map[string][]domain.Message // oldest first: the stand-in cache
	windows   map[string]*window
	listeners map[int]view.Listener
	nextLID   int

	pinCount    int
	phonePins   map[string]bool // stand-in for the phone's pin flag
	localPins   map[string]bool // overrides: true pin, false unpin
	localPinSeq map[string]int  // order of local pins
	nextPinSeq  int
	extrasAdded bool

	avatars     map[string]*avatarState // loaded or loading photos
	avatarCalls map[string]int          // Avatar calls per conversation (tests)

	gaia gaiaHeld // pasted cookies between attempts, see gaia.go

	failNextUnpair    bool
	unconfirmNextSend bool

	done chan struct{}
	wg   sync.WaitGroup
}

var _ view.Backend = (*Backend)(nil)

// New starts a preview backend. Call Close when done.
func New(opts Options) *Backend {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	b := &Backend{
		opts: opts,
		fake: fake.New(fake.Options{
			Paired:        opts.Paired,
			Now:           opts.Now,
			PairingDelay:  opts.PairingDelay,
			IncomingEvery: opts.IncomingEvery,
		}),
		status:      view.Status{State: domain.StateUnpaired, Paired: opts.Paired},
		pinCount:    opts.Pins,
		localPins:   map[string]bool{},
		localPinSeq: map[string]int{},
		history:     map[string][]domain.Message{},
		windows:     map[string]*window{},
		listeners:   map[int]view.Listener{},
		avatars:     map[string]*avatarState{},
		avatarCalls: map[string]int{},
		done:        make(chan struct{}),
	}
	b.wg.Add(1)
	go b.drainEvents()
	if opts.Paired && opts.StartPaused {
		b.status.State = domain.StateActiveElsewhere
		b.status.Cause = domain.CauseStartedPaused
	} else if opts.Paired {
		b.status.State = domain.StateConnecting
		b.goConnect()
	}
	return b
}

// Close stops the fake and waits for background work.
func (b *Backend) Close() error {
	select {
	case <-b.done:
		return nil
	default:
	}
	close(b.done)
	err := b.fake.Close()
	b.wg.Wait()
	return err
}

// Status implements view.Backend.
func (b *Backend) Status() view.Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.status
	s.Banners = append([]view.Banner(nil), b.status.Banners...)
	return s
}

// Conversations implements view.Backend.
func (b *Backend) Conversations() []domain.Conversation {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]domain.Conversation, len(b.convs))
	for i, c := range b.convs {
		out[i] = c
		out[i].Participants = append([]domain.Participant(nil), c.Participants...)
	}
	return out
}

// Subscribe implements view.Backend.
func (b *Backend) Subscribe(l view.Listener) func() {
	b.mu.Lock()
	id := b.nextLID
	b.nextLID++
	b.listeners[id] = l
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.listeners, id)
		b.mu.Unlock()
	}
}

// notify calls every listener. Call it without holding mu.
func (b *Backend) notify(changes ...view.Change) {
	b.mu.Lock()
	ls := make([]view.Listener, 0, len(b.listeners))
	for _, l := range b.listeners {
		ls = append(ls, l)
	}
	b.mu.Unlock()
	for _, c := range changes {
		for _, l := range ls {
			l(c)
		}
	}
}

// goRun runs fn on a tracked goroutine with a bounded context.
func (b *Backend) goRun(fn func(ctx context.Context)) {
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()
		go func() {
			select {
			case <-b.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		fn(ctx)
	}()
}
