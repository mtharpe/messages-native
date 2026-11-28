package fake

import (
	"fmt"
	"strconv"
	"time"

	"messages-native/internal/domain"
)

// SetState forces a connection state and emits it, to drive every UI state.
// StateUnpaired also drops the session, as a fatal error or a revoke would.
// It checks nothing: SetState(StateReady) on an unpaired fake allows queries.
func (m *Messenger) SetState(state domain.ConnState, err error) {
	m.SetStateWithCause(state, domain.CauseNone, err)
}

// SetStateWithCause is SetState with a failure cause (e.g. CauseNetwork to
// show the offline banner).
func (m *Messenger) SetStateWithCause(state domain.ConnState, cause domain.ConnCause, err error) {
	m.mu.Lock()
	m.state = state
	if state == domain.StateUnpaired {
		m.paired = false
	}
	m.mu.Unlock()
	m.emit(domain.ConnStateChanged{State: state, Cause: cause, Err: err})
}

// RefreshSession emits SessionChanged, as a token refresh does.
func (m *Messenger) RefreshSession() {
	m.emit(domain.SessionChanged{})
}

// FailNextSend makes the next SendText fail with ErrSendFailed wrapping err.
func (m *Messenger) FailNextSend(err error) {
	m.mu.Lock()
	m.failNextSend = err
	m.mu.Unlock()
}

// Receive delivers an incoming message from the conversation's contact.
func (m *Messenger) Receive(convID, text string) (domain.Message, error) {
	m.mu.Lock()
	conv, ok := m.conversations[convID]
	if !ok {
		m.mu.Unlock()
		return domain.Message{}, fmt.Errorf("%w: %s", domain.ErrConversationNotFound, convID)
	}
	contact := firstContact(conv)
	msg := domain.Message{
		ID:         m.newID(convID + "-in-"),
		ConvID:     convID,
		SenderID:   contact.ID,
		SenderName: contact.Name,
		Text:       text,
		Timestamp:  m.opts.Now(),
		Status:     domain.StatusDelivered,
	}
	m.messages[convID] = append(m.messages[convID], msg)
	conv.LastActivity, conv.Preview, conv.Unread = msg.Timestamp, msg.Text, true
	updated := copyConversation(conv)
	m.mu.Unlock()

	m.emit(domain.MessageReceived{Message: msg}, domain.ConversationUpdated{Conversation: updated})
	return msg, nil
}

// DeleteMessage removes a message as if deleted on the phone, and emits
// MessageDeleted.
func (m *Messenger) DeleteMessage(convID, msgID string) error {
	m.mu.Lock()
	msgs := m.messages[convID]
	i := indexOfMessage(msgs, msgID)
	if i < 0 {
		m.mu.Unlock()
		return fmt.Errorf("%w: no such message", domain.ErrInvalidArgument)
	}
	remaining := append(msgs[:i:i], msgs[i+1:]...)
	m.messages[convID] = remaining
	events := []domain.Event{domain.MessageDeleted{ConvID: convID, MessageID: msgID}}
	if i == len(msgs)-1 {
		conv := m.conversations[convID]
		conv.Preview = ""
		if n := len(remaining); n > 0 {
			conv.LastActivity, conv.Preview = remaining[n-1].Timestamp, remaining[n-1].Text
		}
		events = append(events, domain.ConversationUpdated{Conversation: copyConversation(conv)})
	}
	m.mu.Unlock()
	m.emit(events...)
	return nil
}

func firstContact(conv *domain.Conversation) domain.Participant {
	for _, p := range conv.Participants {
		if !p.IsMe {
			return p
		}
	}
	return domain.Participant{}
}

// deliverIncomingLoop sends a fake message on a timer while connected.
func (m *Messenger) deliverIncomingLoop(every time.Duration) {
	defer m.workers.Done()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	turn := 0
	for {
		select {
		case <-m.done:
			return
		case <-ticker.C:
		}
		m.mu.Lock()
		connected := m.isConnected()
		m.mu.Unlock()
		if !connected {
			continue
		}
		conv := seedData[turn%len(seedData)]
		turn++
		_, _ = m.Receive(conv.id, "New message #"+strconv.Itoa(turn))
	}
}
