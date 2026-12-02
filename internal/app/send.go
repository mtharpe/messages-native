package app

import (
	"context"
	"errors"
	"strings"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Send implements view.Backend. The tmp ID is written to the outbox BEFORE
// SendText (ADR §11.5), so a send cut short by a crash can be checked on the
// next sync. When Ready the lane runs a drain right after queuing it, so an
// older backlog always goes first (FIFO, even just after a reconnect);
// otherwise it waits (Queued) for the drain on Ready. Composing needs a
// pairing (R-CA-9). The bool reports whether the outbox accepted the item:
// the UI keeps its draft on false. The pause decision and enqueue share c.mu,
// so a displacement either wins first and rejects, or waits until the item
// is accepted into the active outbox (disk or memory mode).
func (c *Controller) Send(convID, text string) bool {
	if convID == "" || strings.TrimSpace(text) == "" {
		return false
	}
	now := c.deps.Now()
	tmpID := domain.NewTmpID()
	c.mu.Lock()
	if c.closing || c.loggingOut || c.ctx.Err() != nil || !c.status.Paired || c.pausedLocked() || c.phoneID == "" || c.store == nil {
		c.mu.Unlock()
		return false
	}
	item := domain.OutboxItem{ID: tmpID, ConvID: convID, Text: text, CreatedAt: now, TmpID: tmpID, PairingHash: c.phoneID}
	status := domain.StatusQueued
	if c.status.State == domain.StateReady {
		status = domain.StatusSending
	}
	if c.beforeSendEnqueueLocked != nil {
		c.beforeSendEnqueueLocked()
	}
	s := c.store
	if err := s.EnqueueOutbox(item); err != nil {
		c.mu.Unlock()
		return false
	}
	c.pending[item.TmpID] = true
	_ = s.UpsertMessages(convID, []domain.Message{outgoing(item, status)})
	c.window.UpsertMessage(outgoing(item, status))
	c.mu.Unlock()
	c.notify(threadChanged(convID))
	c.goLane(func() {
		if c.isReady() {
			c.drainOutbox() // older items first, then this one
		}
	})
	return true
}

// outgoing is the optimistic message of an outbox item.
func outgoing(item domain.OutboxItem, status domain.MessageStatus) domain.Message {
	return domain.Message{
		ID: item.TmpID, TmpID: item.TmpID, ConvID: item.ConvID, Text: item.Text,
		Timestamp: item.CreatedAt, FromMe: true, Status: status,
	}
}

// sendOutcome is what a send attempt established.
type sendOutcome int

const (
	sendAccepted     sendOutcome = iota // the phone has it; events confirm it
	sendUnknown                         // timed out: resolved by the tmp-ID check
	sendFailed                          // the phone refused it: Failed, Resend only
	sendNotConnected                    // never left: attempt undone, retried later
)

// sendItem counts the attempt in the outbox, then sends. A confirmed send
// leaves the outbox in onStatus. A context error means the outcome is
// unknown: the tmp-ID check runs at once, and the item is never re-sent
// automatically (ADR §11.5). A send refused before reaching the network is
// not an attempt: the count is undone and the item stays Queued.
func (c *Controller) sendItem(item domain.OutboxItem) sendOutcome {
	item.Attempts++
	if err := c.cache().EnqueueOutbox(item); err != nil {
		c.markFailed(item)
		return sendFailed
	}
	ctx, cancel := c.requestCtx(config.RequestTimeout)
	err := c.messenger.SendText(ctx, item.ConvID, item.TmpID, item.Text)
	cancel()
	switch {
	case err == nil:
		return sendAccepted
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		c.markUnknown(item.TmpID)
		c.resolveLater(item)
		return sendUnknown
	case errors.Is(err, domain.ErrNotConnected), errors.Is(err, domain.ErrNotPaired), errors.Is(err, domain.ErrClosed):
		item.Attempts--
		_ = c.cache().EnqueueOutbox(item)
		c.setStatusEverywhere(item, domain.StatusQueued)
		return sendNotConnected
	default:
		c.markFailed(item)
		return sendFailed
	}
}

// markFailed shows the message as Failed; it stays in the outbox for Resend.
func (c *Controller) markFailed(item domain.OutboxItem) {
	m, ok := c.window.SetStatus(item.ConvID, item.TmpID, "", domain.StatusFailed)
	if !ok {
		m = outgoing(item, domain.StatusFailed)
	}
	_ = c.cache().UpsertMessages(item.ConvID, []domain.Message{m})
	c.notify(threadChanged(item.ConvID))
}

// Resend implements view.Backend: a user's explicit retry of a Failed item,
// under its stored tmp ID (domain.Messenger.SendText).
func (c *Controller) Resend(convID, tmpID string) {
	c.goLane(func() {
		item, ok := c.findOutbox(convID, tmpID)
		if !ok {
			return
		}
		if !c.isReady() {
			c.setStatusEverywhere(item, domain.StatusQueued)
			return
		}
		c.setStatusEverywhere(item, domain.StatusSending)
		_ = c.sendItem(item)
		c.drainOutbox() // release the items held behind it
	})
}

// DeleteFailed implements view.Backend: drop the item and its message.
func (c *Controller) DeleteFailed(convID, tmpID string) {
	c.goLane(func() {
		c.removeOutbox(tmpID)
		_ = c.cache().DeleteMessage(convID, tmpID)
		if c.window.Remove(convID, tmpID) {
			c.notify(threadChanged(convID))
		}
		if c.isReady() {
			c.drainOutbox() // release the items held behind it
		}
	})
}

func (c *Controller) findOutbox(convID, tmpID string) (domain.OutboxItem, bool) {
	items, err := c.cache().Outbox()
	if err != nil {
		return domain.OutboxItem{}, false
	}
	for _, it := range items {
		if it.ConvID == convID && it.TmpID == tmpID {
			return it, true
		}
	}
	return domain.OutboxItem{}, false
}

func (c *Controller) setStatusEverywhere(item domain.OutboxItem, status domain.MessageStatus) {
	m, ok := c.window.SetStatus(item.ConvID, item.TmpID, "", status)
	if !ok {
		m = outgoing(item, status)
	}
	_ = c.cache().UpsertMessages(item.ConvID, []domain.Message{m})
	c.notify(threadChanged(item.ConvID))
}
