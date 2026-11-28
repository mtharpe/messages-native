package store

import (
	"slices"

	"messages-native/internal/domain"
)

// Thread returns a copy of a thread window (empty when not loaded).
func (w *Window) Thread(convID string) ThreadSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[convID]
	if !ok {
		return ThreadSnapshot{}
	}
	return ThreadSnapshot{Messages: slices.Clone(t.msgs), HasOlder: t.hasOlder, HasNewer: t.hasNewer, Loading: t.loading}
}

// Loaded reports whether convID has a window.
func (w *Window) Loaded(convID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, ok := w.threads[convID]
	return ok
}

// SetThread replaces a window with msgs (any order) and makes it the most
// recently used; the least recently used window beyond the cap is dropped.
func (w *Window) SetThread(convID string, msgs []domain.Message, hasOlder bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := &thread{msgs: slices.Clone(msgs), hasOlder: hasOlder}
	sortOldestFirst(t.msgs)
	if over := len(t.msgs) - w.maxMsgs; over > 0 { // keep the newest
		t.msgs, t.hasOlder = t.msgs[over:], true
	}
	w.threads[convID] = t
	w.touch(convID)
}

// touch marks convID as most recently used and applies the LRU cap.
func (w *Window) touch(convID string) {
	w.recent = slices.DeleteFunc(w.recent, func(id string) bool { return id == convID })
	w.recent = append(w.recent, convID)
	for len(w.recent) > w.maxThr {
		delete(w.threads, w.recent[0])
		w.recent = w.recent[1:]
	}
}

// PrependOlder adds an older page. To stay under the cap it drops the newest
// messages, and then HasNewer turns true.
func (w *Window) PrependOlder(convID string, older []domain.Message, hasOlder bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[convID]
	if !ok {
		return
	}
	t.msgs = merge(t.msgs, older)
	t.hasOlder = hasOlder
	if over := len(t.msgs) - w.maxMsgs; over > 0 {
		t.msgs, t.hasNewer = t.msgs[:w.maxMsgs], true
	}
}

// AppendNewer adds a newer page (after the window dropped its newest). It
// drops the oldest to stay under the cap, and then HasOlder turns true.
func (w *Window) AppendNewer(convID string, newer []domain.Message, hasNewer bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[convID]
	if !ok {
		return
	}
	t.msgs = merge(t.msgs, newer)
	t.hasNewer = hasNewer
	w.trimOldest(t)
}

func (w *Window) trimOldest(t *thread) {
	if over := len(t.msgs) - w.maxMsgs; over > 0 {
		t.msgs, t.hasOlder = t.msgs[over:], true
	}
}

// SetLoading flags a page fetch in flight.
func (w *Window) SetLoading(convID string, loading bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.threads[convID]; ok {
		t.loading = loading
	}
}

// merge upserts msgs into an oldest-first slice by ID and keeps it sorted.
func merge(into, msgs []domain.Message) []domain.Message {
	for _, m := range msgs {
		if i := slices.IndexFunc(into, func(o domain.Message) bool { return o.ID == m.ID }); i >= 0 {
			into[i] = m
		} else {
			into = append(into, m)
		}
	}
	sortOldestFirst(into)
	return into
}
