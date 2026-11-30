package preview

import (
	"context"
	"sort"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// goConnect connects the fake and loads the list once Ready.
func (b *Backend) goConnect() {
	b.goRun(func(ctx context.Context) {
		_ = b.fake.Connect(ctx) // state changes arrive as events
	})
}

// UseHere implements view.Backend.
func (b *Backend) UseHere() {
	b.goRun(func(ctx context.Context) { _ = b.fake.UseHere(ctx) })
}

// onState applies a connection state from the fake.
func (b *Backend) onState(state domain.ConnState, cause domain.ConnCause) {
	b.mu.Lock()
	b.status.State, b.status.Cause = state, cause
	if state == domain.StateUnpaired {
		b.status.Paired = false
		b.convs, b.history, b.windows = nil, map[string][]domain.Message{}, map[string]*window{}
		b.avatars = map[string]*avatarState{} // photos go with the cache (ADR §13.4)
	}
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.StatusChanged}, view.Change{Kind: view.ConversationsChanged})
	if state == domain.StateReady {
		b.goRun(b.syncAfterReady)
	}
}

// syncAfterReady refreshes the list, the open threads and drains the outbox.
func (b *Backend) syncAfterReady(ctx context.Context) {
	convs, err := b.fake.ListConversations(ctx, listLimit)
	if err != nil {
		return
	}
	b.mu.Lock()
	for _, c := range convs {
		b.upsertConvLocked(c)
	}
	b.addExtraConversationsLocked()
	if b.phonePins == nil {
		b.choosePinsLocked()
	}
	open := make([]string, 0, len(b.windows))
	for id := range b.windows {
		open = append(open, id)
	}
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ConversationsChanged})
	for _, id := range open {
		b.fetchNewest(ctx, id)
	}
	b.drainOutbox(ctx)
}

// upsertConvLocked inserts or replaces a conversation and keeps the order.
func (b *Backend) upsertConvLocked(c domain.Conversation) {
	replaced := false
	for i := range b.convs {
		if b.convs[i].ID == c.ID {
			if _, open := b.windows[c.ID]; open {
				c.Unread = false // the user is looking at it
			}
			b.convs[i], replaced = c, true
			break
		}
	}
	if !replaced {
		b.convs = append(b.convs, c)
	}
	sort.SliceStable(b.convs, func(i, j int) bool {
		return b.convs[i].LastActivity.After(b.convs[j].LastActivity)
	})
}
