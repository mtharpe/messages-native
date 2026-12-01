package app

import (
	"messages-native/internal/domain"
)

// eventLoop drains Messenger events until Close. It writes the cache first,
// then the RAM window, then tells the UI. It never calls the Messenger: that
// would deadlock when the event buffer is full (domain.Messenger), so such
// work goes to goWork.
func (c *Controller) eventLoop() {
	for ev := range c.messenger.Events() {
		if c.beforeEvent != nil {
			c.beforeEvent(ev)
		}
		switch e := ev.(type) {
		case domain.MessageReceived:
			c.onMessage(e.Message)
		case domain.MessageStatusChanged:
			c.onStatus(e)
		case domain.ConversationUpdated:
			c.onConversation(e.Conversation)
		case domain.MessageDeleted:
			c.onDeleted(e.ConvID, e.MessageID)
		case domain.ConnStateChanged:
			c.onConnState(e)
		case domain.SessionChanged:
			c.mu.Lock()
			c.sessionChangeSeq++
			c.mu.Unlock()
			c.goWork(c.saveSession)
		}
	}
}

// onMessage stores a new or updated message. Our own echo carries the tmp ID:
// the optimistic copy takes the real ID and leaves the outbox. A replay
// (IsReplay) is stored the same way; there are no notifications in v1.
func (c *Controller) onMessage(m domain.Message) {
	if m.ConvID == "" || m.ID == "" {
		return
	}
	s := c.cache()
	if m.TmpID != "" && m.TmpID != m.ID {
		_ = s.ReplaceTmpID(m.ConvID, m.TmpID, m.ID)
		c.removeOutbox(m.TmpID)
		c.window.ReplaceTmpID(m.ConvID, m.TmpID, m.ID)
	}
	_ = s.UpsertMessages(m.ConvID, []domain.Message{m})
	if c.window.UpsertMessage(m) {
		c.notify(threadChanged(m.ConvID))
	}
}

// onStatus applies a delivery status. A confirmed send leaves the outbox; a
// Failed one stays there for Resend (ADR §11.5).
func (c *Controller) onStatus(e domain.MessageStatusChanged) {
	if e.ConvID == "" {
		return
	}
	s := c.cache()
	if e.TmpID != "" && e.MessageID != "" && e.MessageID != e.TmpID {
		_ = s.ReplaceTmpID(e.ConvID, e.TmpID, e.MessageID)
	}
	if e.TmpID != "" && (e.Status == domain.StatusSent || e.Status == domain.StatusDelivered) {
		c.removeOutbox(e.TmpID)
	}
	m, ok := c.window.SetStatus(e.ConvID, e.TmpID, e.MessageID, e.Status)
	if !ok {
		return
	}
	_ = s.UpsertMessages(e.ConvID, []domain.Message{m})
	c.notify(threadChanged(e.ConvID))
}

func (c *Controller) onConversation(conv domain.Conversation) {
	if conv.ID == "" {
		return
	}
	_ = c.cache().UpsertConversations([]domain.Conversation{conv})
	c.window.UpsertConversations([]domain.Conversation{conv})
	c.dropAgreedOverrides([]domain.Conversation{conv})
	c.notify(listChanged)
}

// onDeleted drops a message the phone deleted; the cache compacts it away later.
func (c *Controller) onDeleted(convID, msgID string) {
	if convID == "" || msgID == "" {
		return
	}
	_ = c.cache().DeleteMessage(convID, msgID)
	if c.window.Remove(convID, msgID) {
		c.notify(threadChanged(convID))
	}
}

// onConnState runs the state machine (ADR §6, §7).
//   - Unpaired while paired and not logging out: a fatal auth error or a
//     revoke. Wipe key, cache, session and memory (R-KC-3, R-CA-7).
//   - Error with a network or server cause: the session is kept; retry.
//   - Ready: bind the phone and sync.
func (c *Controller) onConnState(e domain.ConnStateChanged) {
	c.mu.Lock()
	fatal := e.State == domain.StateUnpaired && c.status.Paired && !c.loggingOut
	if e.State == domain.StateActiveElsewhere {
		c.stopReconnectLocked() // displaced or take-over failed: nothing automatic (R-MM-3)
	}
	c.status.State, c.status.Cause = e.State, e.Cause
	if c.afterConnStateLocked != nil {
		c.afterConnStateLocked()
	}
	c.mu.Unlock()
	c.notify(statusChanged)
	switch {
	case fatal:
		c.goWork(func() { c.wipeAll(domain.CauseAuth) })
	case e.State == domain.StateError && (e.Cause == domain.CauseNetwork || e.Cause == domain.CauseServer):
		c.scheduleReconnect()
	case e.State == domain.StateReady:
		c.resetBackoff()
		c.goWork(c.onReady)
	}
}
