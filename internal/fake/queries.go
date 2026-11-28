package fake

import (
	"context"
	"fmt"
	"sort"

	"messages-native/internal/domain"
)

// ListConversations returns copies, most recent activity first.
func (m *Messenger) ListConversations(ctx context.Context, limit int) ([]domain.Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.queryGuard(ctx, limit); err != nil {
		return nil, err
	}
	list := make([]domain.Conversation, 0, len(m.conversations))
	for _, conv := range m.conversations {
		list = append(list, copyConversation(conv))
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].LastActivity.Equal(list[j].LastActivity) {
			return list[i].ID < list[j].ID
		}
		return list[i].LastActivity.After(list[j].LastActivity)
	})
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

// FetchMessages returns copies of one page of messages, oldest first.
func (m *Messenger) FetchMessages(ctx context.Context, convID string, before *domain.MessageRef, limit int) ([]domain.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.queryGuard(ctx, limit); err != nil {
		return nil, err
	}
	if _, ok := m.conversations[convID]; !ok {
		return nil, domain.ErrConversationNotFound
	}
	all := m.messages[convID]
	end := len(all)
	if before != nil {
		end = olderThan(all, *before)
	}
	start := max(end-limit, 0)
	return append([]domain.Message(nil), all[start:end]...), nil
}

// olderThan returns how many leading messages are older than ref: the
// position of ref's ID when known, otherwise by timestamp (like libgm's cursor).
func olderThan(msgs []domain.Message, ref domain.MessageRef) int {
	if i := indexOfMessage(msgs, ref.ID); i >= 0 {
		return i
	}
	return sort.Search(len(msgs), func(i int) bool { return !msgs[i].Timestamp.Before(ref.Timestamp) })
}

// indexOfMessage returns the position of the message with that ID, or -1.
func indexOfMessage(msgs []domain.Message, id string) int {
	for i, msg := range msgs {
		if msg.ID == id {
			return i
		}
	}
	return -1
}

// queryGuard checks the preconditions of a read. Call with mu held.
func (m *Messenger) queryGuard(ctx context.Context, limit int) error {
	if err := m.guard(ctx); err != nil {
		return err
	}
	if !m.isConnected() {
		return domain.ErrNotConnected
	}
	if limit <= 0 {
		return fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	return nil
}

func copyConversation(conv *domain.Conversation) domain.Conversation {
	out := *conv
	out.Participants = append([]domain.Participant(nil), conv.Participants...)
	return out
}
