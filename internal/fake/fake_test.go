package fake_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

func TestSetStateEmitsEveryState(t *testing.T) {
	m := newReady(t)
	errBoom := errors.New("boom")
	for _, state := range domain.AllConnStates() {
		m.SetState(state, errBoom)
		got, ok := next(t, m).(domain.ConnStateChanged)
		if !ok || got.State != state || !errors.Is(got.Err, errBoom) {
			t.Fatalf("SetState(%s): got %#v", state, got)
		}
	}
}

func TestSetStateUnpairedDropsSession(t *testing.T) {
	m := newReady(t)
	m.SetState(domain.StateUnpaired, nil)
	if _, err := m.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
		t.Fatalf("SessionBlob after fatal unpair: %v", err)
	}
}

func TestRefreshSessionEmitsSessionChanged(t *testing.T) {
	m := newReady(t)
	m.RefreshSession()
	if _, ok := next(t, m).(domain.SessionChanged); !ok {
		t.Fatal("want SessionChanged")
	}
}

func TestUseHereFromActiveElsewhere(t *testing.T) {
	m := newReady(t)
	m.Displace()
	if got := next(t, m).(domain.ConnStateChanged); got.State != domain.StateActiveElsewhere || got.Cause != domain.CauseDisplaced {
		t.Fatalf("Displace: %+v", got)
	}
	if err := m.UseHere(context.Background()); err != nil {
		t.Fatalf("UseHere: %v", err)
	}
	for _, want := range []domain.ConnState{domain.StateTakingOver, domain.StateReady} {
		if got := next(t, m).(domain.ConnStateChanged); got.State != want {
			t.Fatalf("after UseHere: %s, want %s", got.State, want)
		}
	}
}

func TestReceiveUpdatesConversation(t *testing.T) {
	m := newReady(t)
	msg, err := m.Receive("conv-2", "hi there")
	if err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if got := next(t, m).(domain.MessageReceived); got.Message.ID != msg.ID || got.Message.FromMe || got.IsReplay {
		t.Fatalf("MessageReceived: %+v", got)
	}
	conv := next(t, m).(domain.ConversationUpdated).Conversation
	if conv.ID != "conv-2" || !conv.Unread || conv.Preview != "hi there" || !conv.LastActivity.Equal(fixedNow) {
		t.Fatalf("ConversationUpdated: %+v", conv)
	}
	list, _ := m.ListConversations(context.Background(), 1)
	if list[0].ID != "conv-2" {
		t.Fatalf("most recent conversation is %s, want conv-2", list[0].ID)
	}
	if _, err := m.Receive("nope", "x"); !errors.Is(err, domain.ErrConversationNotFound) {
		t.Fatalf("Receive(unknown): %v", err)
	}
}

func TestFailNextSend(t *testing.T) {
	m := newReady(t)
	errPhone := errors.New("phone rejected")
	m.FailNextSend(errPhone)
	err := m.SendText(context.Background(), "conv-1", domain.NewTmpID(), "hello")
	if !errors.Is(err, domain.ErrSendFailed) || !errors.Is(err, errPhone) {
		t.Fatalf("SendText with failure injected: %v", err)
	}
	if err := m.SendText(context.Background(), "conv-1", domain.NewTmpID(), "hello"); err != nil {
		t.Fatalf("failure must apply to one send only: %v", err)
	}
}

func TestSendEmitsFullProgression(t *testing.T) {
	m := newReady(t)
	tmpID := domain.NewTmpID()
	if err := m.SendText(context.Background(), "conv-1", tmpID, "hello"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	want := []domain.MessageStatus{domain.StatusSending, domain.StatusSent, domain.StatusDelivered}
	var got []domain.MessageStatus
	for len(got) < len(want) {
		if changed, ok := next(t, m).(domain.MessageStatusChanged); ok && changed.TmpID == tmpID {
			got = append(got, changed.Status)
		}
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("statuses %v, want %v", got, want)
		}
	}
}

func TestPairingCancelled(t *testing.T) {
	m := fake.New(fake.Options{PairingDelay: time.Hour})
	t.Cleanup(func() { _ = m.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	updates, err := m.StartPairing(ctx)
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	if u := <-updates; u.Step != domain.PairingQR {
		t.Fatalf("first update: %d", u.Step)
	}
	cancel()
	u := <-updates
	if u.Step != domain.PairingFailed || !errors.Is(u.Err, context.Canceled) {
		t.Fatalf("after cancel: %+v", u)
	}
	if _, open := <-updates; open {
		t.Fatal("updates not closed after failure")
	}
}

func TestCloseDuringPairing(t *testing.T) {
	m := fake.New(fake.Options{PairingDelay: time.Hour})
	updates, err := m.StartPairing(context.Background())
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	<-updates
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if u := <-updates; u.Step != domain.PairingFailed || !errors.Is(u.Err, domain.ErrClosed) {
		t.Fatalf("after Close: %+v", u)
	}
}

func TestIncomingTimerDeliversWhileConnected(t *testing.T) {
	m := fake.New(fake.Options{Paired: true, IncomingEvery: time.Millisecond})
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	for {
		if _, ok := next(t, m).(domain.MessageReceived); ok {
			return
		}
	}
}

// A consumer that never reads must not make Close hang.
func TestCloseWithFullEventBuffer(t *testing.T) {
	m := fake.New(fake.Options{Paired: true})
	for range 300 {
		m.RefreshSession()
		if len(m.Events()) == cap(m.Events()) {
			break
		}
	}
	go m.RefreshSession() // blocks on the full buffer until Close
	done := make(chan struct{})
	go func() { _ = m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("Close hung with a full event buffer")
	}
}

func TestReturnedSlicesAreCopies(t *testing.T) {
	m := newReady(t)
	list, _ := m.ListConversations(context.Background(), 1)
	list[0].Participants[0].Name = "mutated"
	again, _ := m.ListConversations(context.Background(), 1)
	if again[0].Participants[0].Name == "mutated" {
		t.Fatal("ListConversations exposes internal state")
	}
}

func TestFetchMessagesBefore(t *testing.T) {
	m := newReady(t)
	ctx := context.Background()
	all, _ := m.FetchMessages(ctx, "conv-1", nil, 50)
	older, err := m.FetchMessages(ctx, "conv-1", domain.RefOf(all[2]), 1)
	if err != nil || len(older) != 1 || older[0].ID != all[1].ID {
		t.Fatalf("page before %s: %+v, err %v", all[2].ID, older, err)
	}
	// An ID the backend never saw pages by timestamp, as libgm's cursor does.
	byTime, err := m.FetchMessages(ctx, "conv-1", &domain.MessageRef{ID: "unknown", Timestamp: all[1].Timestamp}, 50)
	if err != nil || len(byTime) != 1 || byTime[0].ID != all[0].ID {
		t.Fatalf("page before unknown ID: %+v, err %v", byTime, err)
	}
}

func TestDeleteMessageEmitsMessageDeleted(t *testing.T) {
	m := newReady(t)
	ctx := context.Background()
	all, _ := m.FetchMessages(ctx, "conv-1", nil, 50)
	if err := m.DeleteMessage("conv-1", all[0].ID); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	got, ok := next(t, m).(domain.MessageDeleted)
	if !ok || got.ConvID != "conv-1" || got.MessageID != all[0].ID {
		t.Fatalf("event: %#v", got)
	}
	after, _ := m.FetchMessages(ctx, "conv-1", nil, 50)
	if len(after) != len(all)-1 {
		t.Fatalf("message not removed: %d -> %d", len(all), len(after))
	}
}

func TestPairingSuccessEmitsConnecting(t *testing.T) {
	m := fake.New(fake.Options{})
	t.Cleanup(func() { _ = m.Close() })
	updates, err := m.StartPairing(context.Background())
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	for range updates {
	}
	next(t, m) // Pairing
	if _, ok := next(t, m).(domain.SessionChanged); !ok {
		t.Fatal("want SessionChanged")
	}
	if got := next(t, m).(domain.ConnStateChanged); got.State != domain.StateConnecting {
		t.Fatalf("after pairing: %s", got.State)
	}
}

func TestCancelledRepairKeepsSession(t *testing.T) {
	m := fake.New(fake.Options{Paired: true, PairingDelay: time.Hour})
	t.Cleanup(func() { _ = m.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	updates, err := m.StartPairing(ctx)
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	<-updates
	cancel()
	for range updates {
	}
	if _, err := m.SessionBlob(); err != nil {
		t.Fatalf("existing session lost after cancelled re-pair: %v", err)
	}
}

func TestDeletingLastMessageRefreshesPreview(t *testing.T) {
	m := newReady(t)
	ctx := context.Background()
	all, _ := m.FetchMessages(ctx, "conv-1", nil, 50)
	last, previous := all[len(all)-1], all[len(all)-2]
	if err := m.DeleteMessage("conv-1", last.ID); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	next(t, m) // MessageDeleted
	conv := next(t, m).(domain.ConversationUpdated).Conversation
	if conv.Preview != previous.Text || !conv.LastActivity.Equal(previous.Timestamp) {
		t.Fatalf("preview not refreshed: %+v", conv)
	}
}

func TestSetStateWithCause(t *testing.T) {
	m := newReady(t)
	m.SetStateWithCause(domain.StateReconnecting, domain.CauseNetwork, nil)
	got := next(t, m).(domain.ConnStateChanged)
	if got.State != domain.StateReconnecting || got.Cause != domain.CauseNetwork {
		t.Fatalf("got %+v", got)
	}
}

func TestPairedPhoneIDStableAcrossRefresh(t *testing.T) {
	m := newReady(t)
	before, err := m.PairedPhoneID()
	if err != nil || before == "" {
		t.Fatalf("PairedPhoneID: %q, %v", before, err)
	}
	m.RefreshSession()
	if after, _ := m.PairedPhoneID(); after != before {
		t.Fatalf("phone ID changed on refresh: %q -> %q", before, after)
	}
}
