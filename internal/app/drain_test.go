package app

import (
	"context"
	"testing"
	"time"

	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

// phoneHas counts the messages with that text on the fake phone.
func phoneHas(t *testing.T, h *harness, convID, text string) int {
	t.Helper()
	msgs, err := h.spy.Messenger.FetchMessages(context.Background(), convID, nil, 200)
	if err != nil {
		return -1 // not connected yet
	}
	n := 0
	for _, m := range msgs {
		if m.Text == text {
			n++
		}
	}
	return n
}

func goOffline(t *testing.T, h *harness) {
	t.Helper()
	h.spy.SetStateWithCause(domain.StateError, domain.CauseNetwork, nil)
	eventually(t, "offline", func() bool { return h.ctrl.Status().State == domain.StateError })
}

func goOnline(h *harness) { h.spy.SetState(domain.StateReady, nil) }

func statusOf(c *Controller, convID, text string) domain.MessageStatus {
	for _, m := range c.Thread(convID).Messages {
		if m.Text == text {
			return m.Status
		}
	}
	return -1
}

// #13: offline compose, then reconnect: sent in FIFO order, no duplicates.
func TestOfflineQueueDrainsInOrderOnReconnect(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	convs := c.Conversations()
	a, b := convs[0].ID, convs[1].ID
	c.OpenConversation(a)
	goOffline(t, h)
	for _, s := range []struct{ conv, text string }{{a, "a1"}, {b, "b1"}, {a, "a2"}, {a, "a3"}} {
		c.Send(s.conv, s.text)
	}
	eventually(t, "4 queued", func() bool { return c.PendingOutbox() == 4 })
	goOnline(h)
	eventually(t, "drained", func() bool { return c.PendingOutbox() == 0 })
	msgs, err := h.spy.Messenger.FetchMessages(context.Background(), a, nil, 200)
	must(t, err)
	var order []string
	for _, m := range msgs {
		if m.FromMe && (m.Text == "a1" || m.Text == "a2" || m.Text == "a3") {
			order = append(order, m.Text)
		}
	}
	if len(order) != 3 || order[0] != "a1" || order[1] != "a2" || order[2] != "a3" {
		t.Fatalf("phone order %v, want [a1 a2 a3]", order)
	}
	if phoneHas(t, h, b, "b1") != 1 {
		t.Fatal("b1 not sent exactly once")
	}
}

// An item older than 24 h, or queued "in the future" (clock moved back),
// turns Failed and is never sent automatically.
func TestStaleOrFutureItemsAreNeverAutoSent(t *testing.T) {
	for name, shift := range map[string]time.Duration{
		"older than 24 h":  config.OutboxMaxAge + time.Minute,
		"clock moved back": -time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			c := h.start()
			h.pair()
			id := openThread(t, c)
			goOffline(t, h)
			c.Send(id, "stale")
			eventually(t, "queued", func() bool { return c.PendingOutbox() == 1 })
			h.advance(shift)
			goOnline(h)
			eventually(t, "failed", func() bool { return statusOf(c, id, "stale") == domain.StatusFailed })
			if phoneHas(t, h, id, "stale") != 0 {
				t.Fatal("a stale item was sent")
			}
			if c.PendingOutbox() != 1 {
				t.Fatal("a Failed item must stay for Resend or Delete")
			}
		})
	}
}

// R-CA-9: after a crash mid-send (Attempts > 0, outcome unknown) the tmp ID
// decides: found on the phone means done, missing means Failed. Never re-sent.
func TestCrashedSendResolvedByTmpID(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	sentTmp, lostTmp := domain.NewTmpID(), domain.NewTmpID()
	must(t, h.spy.Messenger.SendText(context.Background(), id, sentTmp, "reached the phone"))
	goOffline(t, h)
	now := c.deps.Now()
	for tmp, text := range map[string]string{sentTmp: "reached the phone", lostTmp: "never arrived"} {
		item := domain.OutboxItem{ID: tmp, ConvID: id, Text: text, CreatedAt: now, TmpID: tmp, PairingHash: fake.PhoneID, Attempts: 1}
		must(t, c.cache().EnqueueOutbox(item))
		must(t, c.cache().UpsertMessages(id, []domain.Message{outgoing(item, domain.StatusSending)}))
		c.addPending(tmp)
	}
	goOnline(h)
	eventually(t, "resolved", func() bool {
		lost, ok, _ := c.cache().Message(id, lostTmp)
		return c.PendingOutbox() == 1 && ok && lost.Status == domain.StatusUnconfirmed
	})
	if phoneHas(t, h, id, "reached the phone") != 1 || phoneHas(t, h, id, "never arrived") != 0 {
		t.Fatal("an attempted item was re-sent automatically")
	}
}

// R-CA-9: an item queued under another pairing is dropped, never sent.
func TestItemFromOtherPairingIsDropped(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	goOffline(t, h)
	tmp := domain.NewTmpID()
	item := domain.OutboxItem{ID: tmp, ConvID: id, Text: "old pairing", CreatedAt: c.deps.Now(), TmpID: tmp, PairingHash: "another-phone"}
	must(t, c.cache().EnqueueOutbox(item))
	c.addPending(tmp)
	goOnline(h)
	eventually(t, "dropped", func() bool { return c.PendingOutbox() == 0 })
	if phoneHas(t, h, id, "old pairing") != 0 {
		t.Fatal("an item from another pairing was sent")
	}
	if _, ok, _ := c.cache().Message(id, tmp); ok {
		t.Fatal("the dropped item's message is still cached")
	}
}

// A Failed item waits for the user across reconnects.
func TestFailedItemWaitsForResend(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	h.spy.failSends(domain.ErrSendFailed)
	c.Send(id, "refused")
	eventually(t, "failed", func() bool { return statusOf(c, id, "refused") == domain.StatusFailed })
	h.spy.sendHook.Store(nil)
	goOffline(t, h)
	goOnline(h)
	eventually(t, "reconnected", func() bool { return c.Status().State == domain.StateReady })
	time.Sleep(50 * time.Millisecond) // let a (wrong) drain run
	if phoneHas(t, h, id, "refused") != 0 || statusOf(c, id, "refused") != domain.StatusFailed {
		t.Fatal("a Failed item was sent without Resend")
	}
}

// A timed-out send stays Sending through a grace delay (the phone may store
// it late), then is resolved by its tmp ID: never stuck, never judged early.
func TestTimedOutSendIsResolvedAfterGrace(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	c.mu.Lock()
	c.grace = 200 * time.Millisecond
	c.mu.Unlock()
	h.spy.failSends(context.DeadlineExceeded)
	c.Send(id, "timed out")
	time.Sleep(50 * time.Millisecond)
	if st := statusOf(c, id, "timed out"); st != domain.StatusSending {
		t.Fatalf("status %v during the grace delay, want Sending", st)
	}
	eventually(t, "unconfirmed after the grace delay", func() bool { return statusOf(c, id, "timed out") == domain.StatusUnconfirmed })
}

// FIFO right after a reconnect (code review M1): a message typed while the
// post-Ready sync is still running goes out after the older backlog.
func TestSendDuringSyncKeepsBacklogFirst(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	goOffline(t, h)
	c.Send(id, "older")
	eventually(t, "queued", func() bool { return c.PendingOutbox() == 1 })
	gate := make(chan struct{})
	h.spy.gate.Store(&gate) // the sync after Ready blocks on ListConversations
	defer close(gate)
	goOnline(h)
	eventually(t, "ready", func() bool { return c.Status().State == domain.StateReady })
	c.Send(id, "newer")
	eventually(t, "both sent", func() bool { return phoneHas(t, h, id, "older") == 1 && phoneHas(t, h, id, "newer") == 1 })
	msgs, err := h.spy.Messenger.FetchMessages(context.Background(), id, nil, 200)
	must(t, err)
	var order []string
	for _, m := range msgs {
		if m.Text == "older" || m.Text == "newer" {
			order = append(order, m.Text)
		}
	}
	if len(order) != 2 || order[0] != "older" {
		t.Fatalf("phone order %v, want [older newer]", order)
	}
}

// Sends refused before reaching the phone are retried on later reconnects
// (the attempt is undone), and turn Failed after OutboxMaxRetries.
func TestRefusedSendsRetryThenFail(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	h.spy.failSends(domain.ErrNotConnected)
	c.Send(id, "flaky")
	eventually(t, "queued", func() bool { return statusOf(c, id, "flaky") == domain.StatusQueued })
	for i := range config.OutboxMaxRetries {
		goOffline(t, h)
		goOnline(h)
		want := i + 1
		eventually(t, "retry counted", func() bool {
			tmp := firstOutboxTmp(t, c) // takes c.mu itself: read it first
			c.mu.Lock()
			n := c.retries[tmp]
			c.mu.Unlock()
			return n == want || statusOf(c, id, "flaky") == domain.StatusFailed
		})
	}
	eventually(t, "failed after retries", func() bool { return statusOf(c, id, "flaky") == domain.StatusFailed })
	items, err := c.cache().Outbox()
	if err != nil || len(items) != 1 || items[0].Attempts != 0 {
		t.Fatalf("outbox %+v %v: refused sends must not count as attempts", items, err)
	}
}

func firstOutboxTmp(t *testing.T, c *Controller) string {
	items, err := c.cache().Outbox()
	if err != nil || len(items) == 0 {
		return ""
	}
	return items[0].TmpID
}

// Reconnect prefetches the newest page of recent threads into the cache.
func TestReadyPrefetchesRecentThreads(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	for _, conv := range c.Conversations() {
		eventually(t, "prefetched "+conv.ID, func() bool {
			page, err := c.cache().Messages(conv.ID, nil, 1)
			return err == nil && len(page) == 1
		})
	}
}

// FIFO per conversation (security N1): behind a Failed item, the later items
// of that conversation stay Queued; other conversations still drain.
func TestFailedItemHoldsItsConversationOnly(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	a := openThread(t, c) // loaded first, so the window holds a1 (no race)
	var b string
	for _, conv := range c.Conversations() {
		if conv.ID != a {
			b = conv.ID
			break
		}
	}
	goOffline(t, h)
	c.Send(a, "a1")
	eventually(t, "a1 queued", func() bool { return c.PendingOutbox() == 1 })
	h.advance(config.OutboxMaxAge + time.Minute) // a1 will be too old: Failed
	c.Send(a, "a2")
	c.Send(b, "b1")
	eventually(t, "3 queued", func() bool { return c.PendingOutbox() == 3 })
	goOnline(h)
	eventually(t, "b1 sent", func() bool { return phoneHas(t, h, b, "b1") == 1 })
	eventually(t, "a1 failed", func() bool { return statusOf(c, a, "a1") == domain.StatusFailed })
	if phoneHas(t, h, a, "a2") != 0 {
		t.Fatal("a2 overtook the Failed a1")
	}
	// b1 leaves the outbox when its confirmation event is processed, which
	// can lag the phone having it (slow CI runners): wait, don't sample once.
	eventually(t, "a1 and a2 still pending", func() bool { return c.PendingOutbox() == 2 })
	if statusOf(c, a, "a2") != domain.StatusQueued {
		t.Fatalf("a2 status %v, want Queued", statusOf(c, a, "a2"))
	}
	c.DeleteFailed(a, firstOutboxTmp(t, c)) // the user resolves a1
	goOffline(t, h)
	goOnline(h)
	eventually(t, "a2 sent after a1 was resolved", func() bool { return phoneHas(t, h, a, "a2") == 1 })
}

// G1: a second Send during a timed-out send's grace delay must not judge it
// early. a1 stays Sending, a2 waits behind it; after the grace a1 is
// Unconfirmed (it may have gone out) and a2 still waits for the user.
// Deleting a1 then releases a2 without a reconnect (H1).
func TestGraceIsRespectedByLaterDrains(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	c.mu.Lock()
	c.grace = 300 * time.Millisecond
	c.mu.Unlock()
	h.spy.failSends(context.DeadlineExceeded)
	c.Send(id, "a1")
	eventually(t, "a1 attempted and timed out", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return len(c.unknownSince) == 1
	})
	h.spy.sendHook.Store(nil)
	c.Send(id, "a2") // triggers a drain inside a1's grace delay
	eventually(t, "a2 held", func() bool { return statusOf(c, id, "a2") == domain.StatusQueued })
	if st := statusOf(c, id, "a1"); st != domain.StatusSending {
		t.Fatalf("a1 judged during its grace delay: %v", st)
	}
	eventually(t, "a1 unconfirmed", func() bool { return statusOf(c, id, "a1") == domain.StatusUnconfirmed })
	if phoneHas(t, h, id, "a2") != 0 {
		t.Fatal("a2 overtook the unconfirmed a1")
	}
	c.DeleteFailed(id, tmpOf(c, id, "a1"))
	eventually(t, "a2 released without a reconnect", func() bool { return phoneHas(t, h, id, "a2") == 1 })
}

// H1: a successful Resend releases the items held behind it at once.
func TestResendReleasesHeldItems(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	h.spy.failSends(domain.ErrSendFailed)
	c.Send(id, "first")
	eventually(t, "first failed", func() bool { return statusOf(c, id, "first") == domain.StatusFailed })
	h.spy.sendHook.Store(nil)
	c.Send(id, "second")
	eventually(t, "second held", func() bool { return statusOf(c, id, "second") == domain.StatusQueued })
	c.Resend(id, tmpOf(c, id, "first"))
	eventually(t, "both sent in order, no reconnect", func() bool {
		return phoneHas(t, h, id, "first") == 1 && phoneHas(t, h, id, "second") == 1
	})
	msgs, err := h.spy.Messenger.FetchMessages(context.Background(), id, nil, 200)
	must(t, err)
	var order []string
	for _, m := range msgs {
		if m.Text == "first" || m.Text == "second" {
			order = append(order, m.Text)
		}
	}
	if len(order) != 2 || order[0] != "first" {
		t.Fatalf("phone order %v", order)
	}
}

func tmpOf(c *Controller, convID, text string) string {
	for _, m := range c.Thread(convID).Messages {
		if m.Text == text {
			return m.TmpID
		}
	}
	return ""
}

// #19: a send left by a crash (Attempts > 0 in the outbox at launch) shows
// Not confirmed at once, before any network, and is never sent automatically.
func TestCrashLeftoverIsUnconfirmedAtLaunch(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	tmp := domain.NewTmpID()
	item := domain.OutboxItem{ID: tmp, ConvID: id, Text: "mid-crash", CreatedAt: c.deps.Now(), TmpID: tmp, PairingHash: fake.PhoneID, Attempts: 1}
	goOffline(t, h)
	must(t, c.cache().EnqueueOutbox(item))
	must(t, c.cache().UpsertMessages(id, []domain.Message{outgoing(item, domain.StatusSending)}))
	h.stop()

	block := make(chan struct{})
	h.newSpy = func(paired bool) *spyMessenger {
		return &spyMessenger{Messenger: fake.New(fake.Options{Paired: paired}), blockList: block}
	}
	c = h.start() // Start is synchronous: checked before any Ready
	defer close(block)
	m, ok, err := c.cache().Message(id, tmp)
	if err != nil || !ok || m.Status != domain.StatusUnconfirmed {
		t.Fatalf("crash leftover at launch: %+v ok=%v err=%v, want Unconfirmed", m, ok, err)
	}
	if c.PendingOutbox() != 1 {
		t.Fatal("the leftover must stay for the user")
	}
}

// #19: an Unconfirmed item is re-checked by tmp ID on later reconnects, so the
// history can confirm it (found: done, never re-sent); not found: it stays
// Unconfirmed and is never sent.
func TestUnconfirmedResolvedByHistoryOnReconnect(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := openThread(t, c)
	sentTmp, lostTmp := domain.NewTmpID(), domain.NewTmpID()
	must(t, h.spy.Messenger.SendText(context.Background(), id, sentTmp, "arrived late"))
	goOffline(t, h)
	now := c.deps.Now()
	for tmp, text := range map[string]string{sentTmp: "arrived late", lostTmp: "really lost"} {
		item := domain.OutboxItem{ID: tmp, ConvID: id, Text: text, CreatedAt: now, TmpID: tmp, PairingHash: fake.PhoneID, Attempts: 1}
		must(t, c.cache().EnqueueOutbox(item))
		must(t, c.cache().UpsertMessages(id, []domain.Message{outgoing(item, domain.StatusUnconfirmed)}))
		c.addPending(tmp)
	}
	goOnline(h)
	eventually(t, "history confirms the late one", func() bool {
		_, stillQueued := func() (domain.OutboxItem, bool) { return c.findOutbox(id, sentTmp) }()
		return !stillQueued
	})
	// The RAM pending count drops just after the cache write: wait, don't
	// sample once (slow CI runners).
	eventually(t, "only the lost one pending", func() bool { return c.PendingOutbox() == 1 })
	lost, ok, _ := c.cache().Message(id, lostTmp)
	if !ok || lost.Status != domain.StatusUnconfirmed {
		t.Fatalf("not-found item: %+v, want Unconfirmed", lost)
	}
	if phoneHas(t, h, id, "arrived late") != 1 || phoneHas(t, h, id, "really lost") != 0 {
		t.Fatal("an Unconfirmed item was sent automatically")
	}
}
