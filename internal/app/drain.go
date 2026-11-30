package app

import (
	"time"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// onReady runs on every Ready: bind the phone, refresh the list and the open
// thread, drain the outbox, then prefetch recent threads (ADR §11.5).
func (c *Controller) onReady() {
	if !c.bindPhone() {
		return
	}
	c.sync()
	c.goLane(c.drainOutbox) // after sends already queued, before later ones
	c.goLane(c.kickAvatars) // contact photos go behind the drain (§13.1)
	c.prefetch()
}

// drainOutbox sends queued items in FIFO order, one at a time, while Ready.
// Rules (R-CA-9): a Failed item waits for the user; an item from another
// pairing is dropped; an item queued in the future or more than 24 h ago
// turns Failed; an item already attempted is resolved by its tmp ID, never
// re-sent automatically. FIFO is per conversation: once an item of a
// conversation is Failed, waits for the user or stays unresolved, the later
// items of that conversation are held (Queued), so a reply never arrives
// before the message it follows; other conversations keep draining.
func (c *Controller) drainOutbox() {
	if !c.beginDrain() {
		return
	}
	defer c.endDrain()
	items, err := c.cache().Outbox()
	if err != nil {
		return
	}
	now := c.deps.Now()
	c.mu.Lock()
	phone := c.phoneID
	c.mu.Unlock()
	fetched := map[string][]domain.Message{}
	held := map[string]bool{} // conversations blocked behind an unsent item
	for _, item := range items {
		if !c.isReady() || c.ctx.Err() != nil {
			return
		}
		if st, waits := c.userState(item); waits {
			if st == domain.StatusUnconfirmed && c.resolveUnknown(item, fetched) {
				continue // the history confirmed it; never sent again
			}
			held[item.ConvID] = true // only the user's Resend or Delete
			continue
		}
		switch { // only the send branch is held: the others never send
		case item.PairingHash == "" || item.PairingHash != phone:
			c.dropItem(item) // never sent, so it holds nothing back
		case item.CreatedAt.After(now) || now.Sub(item.CreatedAt) > config.OutboxMaxAge:
			c.markFailed(item)
			held[item.ConvID] = true
		case item.Attempts > 0 && c.inGrace(item, now):
			held[item.ConvID] = true // still in its grace delay: wait
		case item.Attempts > 0:
			if !c.resolveUnknown(item, fetched) {
				held[item.ConvID] = true
			}
		case held[item.ConvID]:
			c.setStatusEverywhere(item, domain.StatusQueued) // waits behind an earlier one
		default:
			c.setStatusEverywhere(item, domain.StatusSending)
			switch c.sendItem(item) {
			case sendNotConnected:
				c.countRetry(item)
				return // the connection dropped: the next Ready resumes
			case sendFailed, sendUnknown:
				held[item.ConvID] = true
			}
		}
	}
}

// userState reports whether an item waits for the user (Failed or
// Unconfirmed: only an explicit Resend sends it) and which of the two. An
// Unconfirmed item is still looked up by tmp ID on every Ready, so the
// history can confirm it later (ADR §11.5); it is never sent automatically.
// One older than the newest page the lookup reads can never be confirmed
// that way and stays Unconfirmed until the user acts: the safe direction.
func (c *Controller) userState(item domain.OutboxItem) (domain.MessageStatus, bool) {
	m, ok, err := c.cache().Message(item.ConvID, item.TmpID)
	if err != nil || !ok {
		return 0, false
	}
	waits := m.Status == domain.StatusFailed || m.Status == domain.StatusUnconfirmed
	return m.Status, waits
}

// markCrashLeftovers runs at launch: an item already attempted by an earlier
// run (Attempts > 0) has an unknown outcome, so it shows Not confirmed right
// away instead of a stale "Sending"; the next Ready checks it by tmp ID.
func (c *Controller) markCrashLeftovers() {
	items, err := c.cache().Outbox()
	if err != nil {
		return
	}
	for _, item := range items {
		if st, waits := c.userState(item); item.Attempts == 0 || (waits && st == domain.StatusFailed) {
			continue
		}
		m := outgoing(item, domain.StatusUnconfirmed)
		if cached, ok, err := c.cache().Message(item.ConvID, item.TmpID); err == nil && ok {
			m = cached
			m.Status = domain.StatusUnconfirmed
		}
		_ = c.cache().UpsertMessages(item.ConvID, []domain.Message{m})
	}
}

// inGrace reports a send that timed out during this launch and is still in
// its grace delay: the drain leaves it alone (and holds its conversation)
// until resolveLater judges it. Items attempted in an earlier launch (a
// crash) have no entry and are resolved at once.
func (c *Controller) inGrace(item domain.OutboxItem, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	since, ok := c.unknownSince[item.TmpID]
	return ok && now.Sub(since) < c.grace
}

func (c *Controller) markUnknown(tmpID string) {
	c.mu.Lock()
	c.unknownSince[tmpID] = c.deps.Now()
	c.mu.Unlock()
}

func (c *Controller) clearUnknown(tmpID string) {
	c.mu.Lock()
	delete(c.unknownSince, tmpID)
	c.mu.Unlock()
}

// countRetry turns an item Failed after OutboxMaxRetries refused sends.
func (c *Controller) countRetry(item domain.OutboxItem) {
	c.mu.Lock()
	c.retries[item.TmpID]++
	exhausted := c.retries[item.TmpID] >= config.OutboxMaxRetries
	if exhausted {
		delete(c.retries, item.TmpID)
	}
	c.mu.Unlock()
	if exhausted {
		c.markFailed(item)
	}
}

// resolveUnknown settles a send whose outcome is unknown (a crash or a
// timeout mid-send): the phone's newest page either holds the tmp ID (sent:
// done) or not (Failed, for a manual Resend). It never re-sends. fetched
// caches pages across items of one drain; nil means no caching. It reports
// whether the item turned out to be sent.
func (c *Controller) resolveUnknown(item domain.OutboxItem, fetched map[string][]domain.Message) bool {
	msgs, ok := fetched[item.ConvID]
	if !ok {
		ctx, cancel := c.requestCtx(config.RequestTimeout)
		page, err := c.messenger.FetchMessages(ctx, item.ConvID, nil, config.PageSize)
		cancel()
		if err != nil {
			return false // still unknown: try again on the next Ready
		}
		_ = c.cache().UpsertMessages(item.ConvID, page)
		msgs = page
		if fetched != nil {
			fetched[item.ConvID] = page
		}
	}
	for _, m := range msgs {
		if m.TmpID == item.TmpID && m.ID != item.TmpID {
			c.confirmSent(item, m)
			return true
		}
	}
	c.clearUnknown(item.TmpID)
	c.setStatusEverywhere(item, domain.StatusUnconfirmed) // may have gone out
	return false
}

// resolveLater settles a timed-out send after a grace delay: the phone may
// store it a few seconds after our deadline, and judging at once would mark a
// delivered message Failed (and invite a duplicate Resend). Until then it
// stays Sending with Attempts > 0; a reconnect in between resolves it too.
func (c *Controller) resolveLater(item domain.OutboxItem) {
	c.mu.Lock()
	grace := c.grace
	c.mu.Unlock()
	time.AfterFunc(grace, func() {
		c.goLane(func() {
			if c.isReady() && c.inOutbox(item) {
				_ = c.resolveUnknown(item, nil)
			}
		})
	})
}

// inOutbox reports whether the item is still pending (an echo may have
// confirmed it during the grace delay).
func (c *Controller) inOutbox(item domain.OutboxItem) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pending[item.TmpID]
}

// confirmSent records that the phone has the message under its real ID.
func (c *Controller) confirmSent(item domain.OutboxItem, real domain.Message) {
	c.clearUnknown(item.TmpID)
	s := c.cache()
	_ = s.ReplaceTmpID(item.ConvID, item.TmpID, real.ID)
	_ = s.UpsertMessages(item.ConvID, []domain.Message{real})
	c.removeOutbox(item.TmpID)
	c.window.ReplaceTmpID(item.ConvID, item.TmpID, real.ID)
	c.window.UpsertMessage(real)
	c.notify(threadChanged(item.ConvID))
}

// dropItem removes an item queued under another pairing: never sent.
func (c *Controller) dropItem(item domain.OutboxItem) {
	c.removeOutbox(item.TmpID)
	_ = c.cache().DeleteMessage(item.ConvID, item.TmpID)
	if c.window.Remove(item.ConvID, item.TmpID) {
		c.notify(threadChanged(item.ConvID))
	}
}

func (c *Controller) beginDrain() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.draining {
		return false
	}
	c.draining = true
	return true
}

func (c *Controller) endDrain() {
	c.mu.Lock()
	c.draining = false
	c.mu.Unlock()
}

// prefetch caches the newest page of the most recent threads, one at a time,
// after everything else, and stops as soon as the app is no longer Ready.
func (c *Controller) prefetch() {
	open := c.openConversation()
	convs := c.window.Conversations()
	for _, conv := range convs[:min(config.PrefetchConversations, len(convs))] {
		if conv.ID == open {
			continue // already refreshed by sync
		}
		if !c.isReady() || c.ctx.Err() != nil {
			return
		}
		ctx, cancel := c.requestCtx(config.RequestTimeout)
		msgs, err := c.messenger.FetchMessages(ctx, conv.ID, nil, config.PageSize)
		cancel()
		if err != nil || len(msgs) == 0 {
			continue
		}
		_ = c.cache().UpsertMessages(conv.ID, msgs)
		if c.window.Loaded(conv.ID) && !c.window.Thread(conv.ID).HasNewer {
			c.window.AppendNewer(conv.ID, msgs, false)
			c.notify(threadChanged(conv.ID))
		}
	}
}
