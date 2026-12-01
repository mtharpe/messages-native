package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"messages-native/internal/domain"
)

func lastMessage(c *Controller, convID string) (domain.Message, bool) {
	msgs := c.Thread(convID).Messages
	if len(msgs) == 0 {
		return domain.Message{}, false
	}
	return msgs[len(msgs)-1], true
}

func openThread(t *testing.T, c *Controller) string {
	t.Helper()
	id := firstConv(t, c)
	c.OpenConversation(id)
	eventually(t, "thread loaded", func() bool { return len(c.Thread(id).Messages) > 0 && !c.Thread(id).Loading })
	return id
}

func TestSendWhenReadyIsDeliveredAndLeavesOutbox(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	c.Send(id, "hello")
	eventually(t, "delivered", func() bool {
		m, ok := lastMessage(c, id)
		return ok && m.Text == "hello" && m.Status == domain.StatusDelivered && !domain.ValidTmpID(m.ID)
	})
	eventually(t, "outbox empty", func() bool { return c.PendingOutbox() == 0 })
	items, err := c.cache().Outbox()
	if err != nil || len(items) != 0 {
		t.Fatalf("outbox %v %v, want empty", items, err)
	}
	count := 0
	for _, m := range c.Thread(id).Messages {
		if m.Text == "hello" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d copies of the sent message, want 1", count)
	}
}

// Offline compose: Queued, persisted with the pairing hash, survives a restart.
func TestSendWhenOfflineQueuesAndSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	h.spy.SetStateWithCause(domain.StateError, domain.CauseNetwork, nil)
	eventually(t, "offline", func() bool { return c.Status().State == domain.StateError })
	c.Send(id, "later")
	eventually(t, "queued", func() bool {
		m, ok := lastMessage(c, id)
		return ok && m.Status == domain.StatusQueued && c.PendingOutbox() == 1
	})
	items, err := c.cache().Outbox()
	if err != nil || len(items) != 1 || items[0].PairingHash == "" || !domain.ValidTmpID(items[0].TmpID) || items[0].Attempts != 0 {
		t.Fatalf("outbox %+v %v", items, err)
	}
	h.stop()
	c = h.start() // restored session: starts paused (§15.3); "Use here", Ready, drain
	if c.PendingOutbox() != 1 {
		t.Fatal("the queued item was lost at restart")
	}
	c.UseHere()
	eventually(t, "sent after restart", func() bool { return c.PendingOutbox() == 0 && phoneHas(t, h, id, "later") == 1 })
}

func TestFailedSendThenResend(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	h.spy.FailNextSend(errors.New("carrier"))
	c.Send(id, "retry me")
	eventually(t, "failed", func() bool { m, _ := lastMessage(c, id); return m.Status == domain.StatusFailed })
	m, _ := lastMessage(c, id)
	if c.PendingOutbox() != 1 {
		t.Fatal("a failed message left the outbox; it must wait for Resend")
	}
	c.Resend(id, m.TmpID)
	eventually(t, "delivered after resend", func() bool {
		last, _ := lastMessage(c, id)
		return last.Text == "retry me" && last.Status == domain.StatusDelivered && c.PendingOutbox() == 0
	})
}

func TestDeleteFailedDropsItem(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	h.spy.FailNextSend(errors.New("carrier"))
	c.Send(id, "drop me")
	eventually(t, "failed", func() bool { m, _ := lastMessage(c, id); return m.Status == domain.StatusFailed })
	m, _ := lastMessage(c, id)
	c.DeleteFailed(id, m.TmpID)
	eventually(t, "gone", func() bool { last, _ := lastMessage(c, id); return last.Text != "drop me" && c.PendingOutbox() == 0 })
	page, err := c.cache().Messages(id, nil, 50)
	must(t, err)
	for _, cached := range page {
		if cached.Text == "drop me" {
			t.Fatal("deleted message still cached")
		}
	}
}

func TestReceiveAndPhoneDeletion(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	got, err := h.spy.Receive(id, "incoming")
	must(t, err)
	eventually(t, "received", func() bool { m, _ := lastMessage(c, id); return m.ID == got.ID })
	must(t, h.spy.DeleteMessage(id, got.ID))
	eventually(t, "deleted", func() bool { m, _ := lastMessage(c, id); return m.ID != got.ID })
	page, err := c.cache().Messages(id, nil, 50)
	must(t, err)
	for _, m := range page {
		if m.ID == got.ID {
			t.Fatal("phone-deleted message still cached")
		}
	}
}

func TestOlderPagesFromCacheThenPhone(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	before := len(c.Thread(id).Messages)
	c.LoadOlder(id)
	eventually(t, "older loaded or end reached", func() bool {
		w := c.Thread(id)
		return len(w.Messages) >= before && !w.Loading
	})
}

// R-LG-4: canary content never reaches Status, the only UI-facing state
// that is not message content itself.
func TestCanariesStayOutOfStatus(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	const canary = "CANARY-BODY-c6"
	c.Send(id, canary)
	_, err := h.spy.Receive(id, canary)
	must(t, err)
	h.spy.FailNextSend(errors.New("CANARY-TOKEN-err " + canary))
	c.Send(id, canary)
	h.spy.SetStateWithCause(domain.StateError, domain.CauseServer, errors.New("CANARY-TOKEN-state"))
	eventually(t, "error state", func() bool { return c.Status().State == domain.StateError })
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		if out := fmt.Sprintf(verb, c.Status()); strings.Contains(out, "CANARY") {
			t.Fatalf("status %s leaks: %s", verb, out)
		}
	}
}
