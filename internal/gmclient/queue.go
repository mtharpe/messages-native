package gmclient

import "sync"

// queuedEvent is a libgm event tagged with the protocol instance it came from.
type queuedEvent struct {
	generation uint64
	evt        any
}

// eventQueue is the non-blocking hand-off between libgm's handler and the
// dispatcher. It is unbounded so the handler never blocks and no message is
// dropped; the dispatcher drains it continuously.
type eventQueue struct {
	mu        sync.Mutex
	items     []queuedEvent
	notify    chan struct{}
	overHigh  bool
	onBacklog func(size int) // called once each time the backlog crosses queueHighWater
}

func newEventQueue(onBacklog func(size int)) *eventQueue {
	return &eventQueue{notify: make(chan struct{}, 1), onBacklog: onBacklog}
}

func (q *eventQueue) push(generation uint64, evt any) {
	q.mu.Lock()
	q.items = append(q.items, queuedEvent{generation: generation, evt: evt})
	crossed := !q.overHigh && len(q.items) >= queueHighWater
	if crossed {
		q.overHigh = true
	}
	size := len(q.items)
	q.mu.Unlock()
	if crossed && q.onBacklog != nil {
		q.onBacklog(size)
	}
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *eventQueue) drain() []queuedEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	items := q.items
	q.items = nil
	q.overHigh = false
	return items
}
