package fake

import (
	"context"
	"fmt"
	"strings"

	"messages-native/internal/domain"
)

// SendText stores the message and reports Sending -> Sent -> Delivered,
// before returning (the port allows events to arrive before SendText returns).
func (m *Messenger) SendText(ctx context.Context, convID, tmpID, text string) error {
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return err
	}
	if !m.isConnected() {
		m.mu.Unlock()
		return domain.ErrNotConnected
	}
	conv, ok := m.conversations[convID]
	if !ok {
		m.mu.Unlock()
		return domain.ErrConversationNotFound
	}
	if strings.TrimSpace(text) == "" {
		m.mu.Unlock()
		return fmt.Errorf("%w: empty text", domain.ErrInvalidArgument)
	}
	if !domain.ValidTmpID(tmpID) {
		m.mu.Unlock()
		return fmt.Errorf("%w: malformed tmpID", domain.ErrInvalidArgument)
	}
	if err := m.failNextSend; err != nil {
		m.failNextSend = nil
		m.mu.Unlock()
		return fmt.Errorf("%w: %w", domain.ErrSendFailed, err)
	}

	msg := domain.Message{
		ID:        m.newID(convID + "-out-"),
		TmpID:     tmpID,
		ConvID:    convID,
		SenderID:  meID,
		Text:      text,
		Timestamp: m.opts.Now(),
		FromMe:    true,
		Status:    domain.StatusDelivered,
	}
	m.messages[convID] = append(m.messages[convID], msg)
	conv.LastActivity, conv.Preview = msg.Timestamp, msg.Text
	updated := copyConversation(conv)
	m.mu.Unlock()

	echo := msg
	echo.Status = domain.StatusSent
	m.emit(
		domain.MessageStatusChanged{ConvID: convID, TmpID: tmpID, Status: domain.StatusSending},
		domain.MessageReceived{Message: echo},
		domain.MessageStatusChanged{ConvID: convID, MessageID: msg.ID, TmpID: tmpID, Status: domain.StatusSent},
		domain.MessageStatusChanged{ConvID: convID, MessageID: msg.ID, TmpID: tmpID, Status: domain.StatusDelivered},
		domain.ConversationUpdated{Conversation: updated},
	)
	return nil
}
