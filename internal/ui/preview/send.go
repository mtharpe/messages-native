package preview

import (
	"context"
	"strings"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// Send implements view.Backend: true when accepted in the preview outbox.
func (b *Backend) Send(convID, text string) bool {
	tmpID := domain.NewTmpID()
	b.mu.Lock()
	if convID == "" || strings.TrimSpace(text) == "" || !b.status.Paired ||
		b.status.State == domain.StateActiveElsewhere || b.status.State == domain.StateTakingOver {
		b.mu.Unlock()
		return false
	}
	ready := b.status.State == domain.StateReady
	status := domain.StatusQueued
	if ready {
		status = domain.StatusSending
	}
	b.upsertMessageLocked(domain.Message{
		TmpID: tmpID, ConvID: convID, Text: text, FromMe: true,
		Timestamp: b.opts.Now(), Status: status,
	})
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ThreadChanged, ConvID: convID})
	if ready {
		b.goRun(func(ctx context.Context) { b.sendOne(ctx, convID, tmpID, text) })
	}
	return true
}

// Resend implements view.Backend.
func (b *Backend) Resend(convID, tmpID string) {
	text, ok := b.setStatusByTmp(convID, tmpID, domain.StatusSending)
	if !ok {
		return
	}
	b.goRun(func(ctx context.Context) { b.sendOne(ctx, convID, tmpID, text) })
}

// DeleteFailed implements view.Backend.
func (b *Backend) DeleteFailed(convID, tmpID string) {
	b.mu.Lock()
	b.removeLocked(convID, func(m domain.Message) bool {
		return m.TmpID == tmpID && (m.Status == domain.StatusFailed || m.Status == domain.StatusUnconfirmed)
	})
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ThreadChanged, ConvID: convID})
}

func (b *Backend) sendOne(ctx context.Context, convID, tmpID, text string) {
	if err := b.fake.SendText(ctx, convID, tmpID, text); err != nil {
		b.mu.Lock()
		status := domain.StatusFailed
		if b.unconfirmNextSend {
			b.unconfirmNextSend, status = false, domain.StatusUnconfirmed
		}
		b.mu.Unlock()
		b.setStatusByTmp(convID, tmpID, status)
	}
}

// drainOutbox sends Queued messages in order, one at a time.
func (b *Backend) drainOutbox(ctx context.Context) {
	b.mu.Lock()
	var queued []domain.Message
	for _, all := range b.history {
		for _, m := range all {
			if m.Status == domain.StatusQueued {
				queued = append(queued, m)
			}
		}
	}
	b.mu.Unlock()
	for _, m := range queued {
		if _, ok := b.setStatusByTmp(m.ConvID, m.TmpID, domain.StatusSending); ok {
			b.sendOne(ctx, m.ConvID, m.TmpID, m.Text)
		}
	}
}

// setStatusByTmp sets the status of our message with that tmp ID and returns
// its text.
func (b *Backend) setStatusByTmp(convID, tmpID string, status domain.MessageStatus) (string, bool) {
	b.mu.Lock()
	text, found := "", false
	for i, m := range b.history[convID] {
		if m.TmpID == tmpID {
			b.history[convID][i].Status = status
			text, found = m.Text, true
			break
		}
	}
	b.mu.Unlock()
	if found {
		b.notify(view.Change{Kind: view.ThreadChanged, ConvID: convID})
	}
	return text, found
}
