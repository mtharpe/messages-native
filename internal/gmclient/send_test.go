package gmclient

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

func TestSendUsesOutgoingParticipantAndSIM(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	sim := &gmproto.SIMPayload{SIMNumber: 2}
	ph.push(&gmproto.Settings{SIMCards: []*gmproto.SIMCard{{
		SIMParticipant: &gmproto.SIMParticipant{ID: fakeOutgoing},
		SIMData:        &gmproto.SIMData{SIMPayload: sim},
	}}})
	// The settings event is handled in order before the next one.
	ph.push(&gmproto.Conversation{ConversationID: "conv-1", DefaultOutgoingID: fakeOutgoing, Name: "Alex Example"})
	awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.ConversationUpdated); return ok })

	tmpID := domain.NewTmpID()
	if err := c.SendText(context.Background(), "conv-1", tmpID, canaryBody); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	ph.mu.Lock()
	req := ph.sent[len(ph.sent)-1]
	ph.mu.Unlock()
	if req.GetTmpID() != tmpID || req.GetMessagePayload().GetTmpID2() != tmpID {
		t.Fatal("tmp ID not set on the request")
	}
	if req.GetMessagePayload().GetParticipantID() != fakeOutgoing || req.GetSIMPayload().GetSIMNumber() != 2 {
		t.Fatalf("participant %q / SIM %v", req.GetMessagePayload().GetParticipantID(), req.GetSIMPayload())
	}
}

func TestSendFailureEmitsFailed(t *testing.T) {
	for name, setup := range map[string]func(*phone){
		"request error":  func(ph *phone) { ph.sendErr = errors.New("CANARY-BODY-error") },
		"phone rejected": func(ph *phone) { ph.sendStatus = gmproto.SendMessageResponse_UNKNOWN },
	} {
		t.Run(name, func(t *testing.T) {
			ph := newPhone()
			c := readyClient(t, ph)
			setup(ph)
			tmpID := domain.NewTmpID()
			err := c.SendText(context.Background(), "conv-1", tmpID, "hello")
			if !errors.Is(err, domain.ErrSendFailed) || containsCanary(err.Error()) {
				t.Fatalf("SendText: %v", err)
			}
			awaitEvent(t, c, func(ev domain.Event) bool {
				changed, ok := ev.(domain.MessageStatusChanged)
				return ok && changed.TmpID == tmpID && changed.Status == domain.StatusFailed
			})
		})
	}
}

func TestSendCancelledIsUnknownOutcome(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.sendErr = context.Canceled
	err := c.SendText(context.Background(), "conv-1", domain.NewTmpID(), "hello")
	if !errors.Is(err, domain.ErrSendFailed) || !errors.Is(err, context.Canceled) {
		t.Fatalf("SendText: %v", err)
	}
}

func TestStatusNeverGoesBack(t *testing.T) {
	tracker := newStatusTracker()
	steps := []struct {
		status domain.MessageStatus
		want   bool
	}{
		{domain.StatusSending, true}, {domain.StatusSending, false}, {domain.StatusSent, true},
		{domain.StatusSending, false}, {domain.StatusDelivered, true}, {domain.StatusFailed, false},
	}
	retry := newStatusTracker()
	for i, step := range []struct {
		status domain.MessageStatus
		want   bool
	}{
		{domain.StatusSending, true}, {domain.StatusFailed, true}, {domain.StatusSent, false},
		{domain.StatusSending, true}, {domain.StatusSent, true}, // a retry under the same tmp ID
	} {
		if got := retry.advance("k", step.status); got != step.want {
			t.Fatalf("retry step %d (%s): got %v", i, step.status, got)
		}
	}
	for i, step := range steps {
		if got := tracker.advance("k", step.status); got != step.want {
			t.Fatalf("step %d (%s): got %v", i, step.status, got)
		}
	}
}

// M3: the outbox retries a Failed item under its stored tmp ID.
func TestRetryUnderSameTmpIDReportsProgress(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	tmpID := domain.NewTmpID()
	ph.sendErr = errBoom
	_ = c.SendText(context.Background(), "conv-1", tmpID, "hello")
	awaitStatus(t, c, tmpID, domain.StatusFailed)
	ph.sendErr = nil
	if err := c.SendText(context.Background(), "conv-1", tmpID, "hello"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	awaitStatus(t, c, tmpID, domain.StatusSending)
	awaitStatus(t, c, tmpID, domain.StatusDelivered)
}

func awaitStatus(t *testing.T, c *Client, tmpID string, status domain.MessageStatus) {
	t.Helper()
	awaitEvent(t, c, func(ev domain.Event) bool {
		changed, ok := ev.(domain.MessageStatusChanged)
		return ok && changed.TmpID == tmpID && changed.Status == status
	})
}

// A resend after an unknown-outcome send (StatusUnconfirmed in the app)
// reports Sending again under the same tmp ID.
func TestResendAfterUnknownOutcomeReportsSending(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	tmpID := domain.NewTmpID()
	ph.sendErr = context.DeadlineExceeded
	_ = c.SendText(context.Background(), "conv-1", tmpID, "hello")
	awaitStatus(t, c, tmpID, domain.StatusSending)
	ph.sendErr = nil
	if err := c.SendText(context.Background(), "conv-1", tmpID, "hello"); err != nil {
		t.Fatalf("resend: %v", err)
	}
	awaitStatus(t, c, tmpID, domain.StatusSending)
	awaitStatus(t, c, tmpID, domain.StatusDelivered)
}
