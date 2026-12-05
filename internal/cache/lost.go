package cache

import "sync"

// lostSignal reports, once, that a store became unusable for this launch
// (#37): a reopen after maintenance failed, so every call now returns
// ErrClosed. Without it the owner would keep a silent, inert store.
type lostSignal struct {
	mu    sync.Mutex
	lost  bool
	fired bool
	fn    func()
}

// set registers the owner's callback; it fires at once if already lost.
func (l *lostSignal) set(fn func()) {
	l.mu.Lock()
	l.fn = fn
	f := l.take()
	l.mu.Unlock()
	if f != nil {
		f()
	}
}

// markLost records the loss; notify reports it. They are apart because the
// loss happens under the store's lock and the owner's callback may Close it.
func (l *lostSignal) markLost() {
	l.mu.Lock()
	l.lost = true
	l.mu.Unlock()
}

func (l *lostSignal) notify() {
	l.mu.Lock()
	f := l.take()
	l.mu.Unlock()
	if f != nil {
		f()
	}
}

// take returns the callback to run, at most once; l.mu is held.
func (l *lostSignal) take() func() {
	if !l.lost || l.fired || l.fn == nil {
		return nil
	}
	l.fired = true
	return l.fn
}

func (s *boltStore) OnUnavailable(fn func()) { s.lost.set(fn) }

func (s *memoryStore) OnUnavailable(func()) {}
