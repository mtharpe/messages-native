package store

import (
	"slices"

	"messages-native/internal/domain"
)

// UpsertMessage puts a live message (received, sent, status change) into its
// window, if that window is loaded. A message newer than a window that has
// dropped its newest part is left to LoadNewer. It reports a change.
func (w *Window) UpsertMessage(m domain.Message) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[m.ConvID]
	if !ok {
		return false
	}
	exists := slices.ContainsFunc(t.msgs, func(o domain.Message) bool { return o.ID == m.ID })
	if !exists && t.hasNewer && len(t.msgs) > 0 && compareMessages(m, t.msgs[len(t.msgs)-1]) > 0 {
		return false
	}
	t.msgs = merge(t.msgs, []domain.Message{m})
	w.trimOldest(t)
	return true
}

// Find returns the message whose ID or TmpID is id.
func (w *Window) Find(convID, id string) (domain.Message, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t, ok := w.threads[convID]; ok {
		if i := indexOf(t.msgs, id); i >= 0 {
			return t.msgs[i], true
		}
	}
	return domain.Message{}, false
}

// SetStatus updates the status of the message whose ID or TmpID matches.
// When realID is set on a message still known by its tmp ID, it takes the
// real ID. It returns the updated message.
func (w *Window) SetStatus(convID, tmpID, realID string, status domain.MessageStatus) (domain.Message, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[convID]
	if !ok {
		return domain.Message{}, false
	}
	i := -1
	for _, id := range []string{realID, tmpID} {
		if id != "" && i < 0 {
			i = indexOf(t.msgs, id)
		}
	}
	if i < 0 {
		return domain.Message{}, false
	}
	m := t.msgs[i]
	m.Status = status
	if realID != "" && m.ID != realID {
		if j := indexOf(t.msgs, realID); j >= 0 && j != i { // the echo arrived first
			t.msgs = slices.Delete(t.msgs, i, i+1)
			k := indexOf(t.msgs, realID)
			t.msgs[k].Status = status
			return t.msgs[k], true
		}
		m.ID = realID
	}
	t.msgs[i] = m
	return m, true
}

// ReplaceTmpID re-keys the optimistic message tmpID as realID, or drops it
// when realID is already in the window.
func (w *Window) ReplaceTmpID(convID, tmpID, realID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[convID]
	if !ok {
		return
	}
	i := slices.IndexFunc(t.msgs, func(o domain.Message) bool { return o.ID == tmpID })
	if i < 0 {
		return
	}
	if slices.ContainsFunc(t.msgs, func(o domain.Message) bool { return o.ID == realID }) {
		t.msgs = slices.Delete(t.msgs, i, i+1)
		return
	}
	t.msgs[i].ID, t.msgs[i].TmpID = realID, tmpID
}

// Remove drops a message (by ID or TmpID) from its window.
func (w *Window) Remove(convID, id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.threads[convID]
	if !ok {
		return false
	}
	i := indexOf(t.msgs, id)
	if i < 0 {
		return false
	}
	t.msgs = slices.Delete(t.msgs, i, i+1)
	return true
}

func indexOf(msgs []domain.Message, id string) int {
	return slices.IndexFunc(msgs, func(o domain.Message) bool { return o.ID == id || o.TmpID == id })
}
