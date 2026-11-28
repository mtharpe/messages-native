package messengertest

import (
	"testing"

	"messages-native/internal/domain"
)

// contractMessageText is sent by the suite; recognisable on a test phone.
const contractMessageText = "messengertest contract message"

// statusRank orders the non-failed statuses; a status must never go back.
var statusRank = map[domain.MessageStatus]int{
	domain.StatusSending:   0,
	domain.StatusSent:      1,
	domain.StatusDelivered: 2,
}

// A Messenger never reports Queued: the outbox lives in the app (ADR §11.5).

// sendTarget returns the conversation the send tests use, or skips them on a
// live backend without an explicit target.
func sendTarget(t *testing.T, m domain.Messenger, cfg config) string {
	t.Helper()
	if cfg.sendConvID != "" {
		return cfg.sendConvID
	}
	if cfg.live {
		t.Skip("live backend without SendTo: not sending to a real conversation")
	}
	return firstConversation(t, m).ID
}

// Validation failures send nothing, but they still need a real target ID.
func testSendTextValidation(t *testing.T, newMessenger factory, cfg config) {
	m := pairAndConnect(t, newMessenger)
	ctx := testContext(t, EventTimeout)
	convID := sendTarget(t, m, cfg)

	for _, text := range []string{"", "   ", "\n\t"} {
		err := m.SendText(ctx, convID, domain.NewTmpID(), text)
		expectErr(t, "SendText(blank)", err, domain.ErrInvalidArgument)
	}
	for _, tmpID := range []string{"", "tmp_123456789012", "not-a-uuid", "6BA7B810-9DAD-41D1-80B4-00C04FD430C8"} {
		err := m.SendText(ctx, convID, tmpID, contractMessageText)
		expectErr(t, "SendText(malformed tmpID)", err, domain.ErrInvalidArgument)
	}
	err := m.SendText(ctx, "no-such-conversation", domain.NewTmpID(), contractMessageText)
	expectErr(t, "SendText(unknown conversation)", err, domain.ErrConversationNotFound)
}

func testSendTextStatusProgression(t *testing.T, newMessenger factory, cfg config) {
	m := pairAndConnect(t, newMessenger)
	ctx := testContext(t, EventTimeout)
	convID := sendTarget(t, m, cfg)

	tmpID := domain.NewTmpID()
	if err := m.SendText(ctx, convID, tmpID, contractMessageText); err != nil {
		t.Fatalf("SendText: %v", err)
	}

	messageID := awaitSent(t, m, convID, tmpID)
	msgs, err := m.FetchMessages(ctx, convID, nil, messageLimit)
	if err != nil {
		t.Fatalf("FetchMessages after send: %v", err)
	}
	for _, msg := range msgs {
		if msg.ID == messageID {
			if !msg.FromMe || msg.Text != contractMessageText {
				t.Fatal("sent message fetched with wrong FromMe or text")
			}
			return
		}
	}
	t.Fatal("sent message not returned by FetchMessages")
}

// awaitSent follows status events for tmpID until Sent or later, checks that
// the status never goes back, and returns the phone's message ID.
func awaitSent(t *testing.T, m domain.Messenger, convID, tmpID string) string {
	t.Helper()
	lastRank := -1
	for {
		ev := awaitEvent(t, m, func(ev domain.Event) bool {
			changed, ok := ev.(domain.MessageStatusChanged)
			return ok && changed.TmpID == tmpID
		})
		changed := ev.(domain.MessageStatusChanged)
		if changed.ConvID != convID {
			t.Fatal("status event for the wrong conversation")
		}
		if changed.Status == domain.StatusFailed {
			t.Fatal("send failed")
		}
		rank, known := statusRank[changed.Status]
		if !known || rank < lastRank {
			t.Fatalf("status went from rank %d to %s", lastRank, changed.Status)
		}
		lastRank = rank
		if rank >= statusRank[domain.StatusSent] {
			if changed.MessageID == "" {
				t.Fatalf("status %s without a message ID", changed.Status)
			}
			return changed.MessageID
		}
	}
}
