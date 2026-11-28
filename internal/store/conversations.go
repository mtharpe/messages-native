package store

import (
	"cmp"
	"slices"

	"messages-native/internal/domain"
)

// Conversations returns a copy of the list, most recent activity first.
func (w *Window) Conversations() []domain.Conversation {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]domain.Conversation, len(w.convs))
	for i, c := range w.convs {
		c.Participants = slices.Clone(c.Participants)
		out[i] = c
	}
	return out
}

// Conversation returns one conversation of the list.
func (w *Window) Conversation(id string) (domain.Conversation, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range w.convs {
		if c.ID == id {
			c.Participants = slices.Clone(c.Participants)
			return c, true
		}
	}
	return domain.Conversation{}, false
}

// UpsertConversations replaces conversations by ID and keeps the list sorted
// and capped.
func (w *Window) UpsertConversations(convs []domain.Conversation) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range convs {
		c.Participants = slices.Clone(c.Participants)
		if i := slices.IndexFunc(w.convs, func(o domain.Conversation) bool { return o.ID == c.ID }); i >= 0 {
			w.convs[i] = c
		} else {
			w.convs = append(w.convs, c)
		}
	}
	slices.SortStableFunc(w.convs, func(a, b domain.Conversation) int {
		if c := b.LastActivity.Compare(a.LastActivity); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if len(w.convs) > w.maxConv {
		w.convs = w.convs[:w.maxConv]
	}
}
