package preview

import (
	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// drainEvents is the only reader of the fake's Events. It never calls the
// fake itself (domain.Messenger contract): work goes to goRun.
func (b *Backend) drainEvents() {
	defer b.wg.Done()
	for ev := range b.fake.Events() {
		switch e := ev.(type) {
		case domain.ConnStateChanged:
			b.onState(e.State, e.Cause)
		case domain.ConversationUpdated:
			b.mu.Lock()
			b.upsertConvLocked(e.Conversation)
			b.mu.Unlock()
			b.notify(view.Change{Kind: view.ConversationsChanged})
		case domain.MessageReceived:
			b.mu.Lock()
			b.upsertMessageLocked(e.Message)
			b.mu.Unlock()
			b.notify(view.Change{Kind: view.ThreadChanged, ConvID: e.Message.ConvID})
		case domain.MessageStatusChanged:
			b.mu.Lock()
			b.updateStatusLocked(e)
			b.mu.Unlock()
			b.notify(view.Change{Kind: view.ThreadChanged, ConvID: e.ConvID})
		case domain.MessageDeleted:
			b.mu.Lock()
			b.removeLocked(e.ConvID, func(m domain.Message) bool { return m.ID == e.MessageID })
			b.mu.Unlock()
			b.notify(view.Change{Kind: view.ThreadChanged, ConvID: e.ConvID})
		case domain.SessionChanged:
			b.mu.Lock()
			b.status.Paired = true
			b.removeBannerLocked(view.BannerUnpairFailed)
			b.mu.Unlock()
			b.notify(view.Change{Kind: view.StatusChanged})
		}
	}
}
