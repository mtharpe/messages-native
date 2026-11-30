package gmclient

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

func TestAlertsMapToActiveElsewhereAndUseHere(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.push(&gmproto.UserAlertEvent{AlertType: gmproto.AlertType_BROWSER_INACTIVE})
	awaitEvent(t, c, isState(domain.StateActiveElsewhere))
	before := ph.setActive.Load()
	if err := c.UseHere(context.Background()); err != nil {
		t.Fatalf("UseHere: %v", err)
	}
	if ph.setActive.Load() != before+1 {
		t.Fatal("UseHere must call SetActiveSession")
	}
	awaitEvent(t, c, isState(domain.StateReady))
}

func TestConnectionStateEvents(t *testing.T) {
	cases := []struct {
		name      string
		down, up  any
		downState domain.ConnState
	}{
		{"phone offline", &events.PhoneNotResponding{}, &events.PhoneRespondingAgain{}, domain.StatePhoneOffline},
		{"listen error", &events.ListenTemporaryError{Error: errBoom}, &events.ListenRecovered{}, domain.StateReconnecting},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ph := newPhone()
			c := readyClient(t, ph)
			ph.push(tc.down)
			awaitEvent(t, c, isState(tc.downState))
			ph.push(tc.up)
			awaitEvent(t, c, isState(domain.StateReady))
		})
	}
}

func TestFatalEventsUnpair(t *testing.T) {
	unauthorized := events.HTTPError{Action: "polling", Resp: &http.Response{StatusCode: http.StatusUnauthorized}}
	cases := map[string]any{
		"revoked from phone":  &gmproto.RevokePairData{},
		"gaia logged out":     &events.GaiaLoggedOut{},
		"invalid credentials": &events.ListenFatalError{Error: events.ErrInvalidCredentials},
		"unpaired 404":        &events.ListenFatalError{Error: events.ErrRequestedEntityNotFound},
		"polling 401":         &events.ListenFatalError{Error: unauthorized},
		"ping 404":            &events.PingFailed{Error: events.ErrRequestedEntityNotFound},
	}
	for name, evt := range cases {
		t.Run(name, func(t *testing.T) {
			ph := newPhone()
			c := readyClient(t, ph)
			ph.push(evt)
			got := awaitEvent(t, c, isState(domain.StateUnpaired)).(domain.ConnStateChanged)
			if !errors.Is(got.Err, domain.ErrSessionRevoked) {
				t.Fatalf("Err = %v, want ErrSessionRevoked", got.Err)
			}
			if _, err := c.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
				t.Fatalf("session kept after fatal error: %v", err)
			}
			if _, err := c.ListConversations(context.Background(), 1); !errors.Is(err, domain.ErrNotConnected) {
				t.Fatalf("still connected: %v", err)
			}
		})
	}
}

func TestNonFatalListenErrorIsErrorState(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.push(&events.ListenFatalError{Error: errors.New("CANARY-BODY-response-text")})
	got := awaitEvent(t, c, isState(domain.StateError)).(domain.ConnStateChanged)
	if !errors.Is(got.Err, domain.ErrProtocol) || containsCanary(got.Err.Error()) {
		t.Fatalf("Err = %q: want ErrProtocol with no raw text", got.Err)
	}
	if _, err := c.SessionBlob(); err != nil {
		t.Fatal("a non-fatal error must keep the session")
	}
}

func TestTokenRefreshEmitsSessionChanged(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.push(&events.AuthTokenRefreshed{})
	awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.SessionChanged); return ok })
}

func TestIncomingMessageReplayAndDelete(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	// The app lists conversations on Ready; that is where sender names come from.
	if _, err := c.ListConversations(context.Background(), 25); err != nil {
		t.Fatalf("ListConversations: %v", err)
	}
	ph.mu.Lock()
	msg := ph.addMessage("conv-1", "participant-a", "hi", gmproto.MessageStatusType_INCOMING_COMPLETE, fakeBaseMicro+1, "")
	ph.mu.Unlock()

	ph.push(&libgm.WrappedMessage{Message: msg, IsOld: true})
	got := awaitEvent(t, c, isMessageReceived).(domain.MessageReceived)
	if !got.IsReplay || got.Message.FromMe || got.Message.SenderName != "Alex Example" || got.Message.Text != "hi" {
		t.Fatalf("replayed message: %+v", got)
	}

	deleted := &gmproto.Message{MessageID: msg.GetMessageID(), ConversationID: "conv-1",
		MessageStatus: &gmproto.MessageStatus{Status: gmproto.MessageStatusType_MESSAGE_DELETED}}
	ph.push(&libgm.WrappedMessage{Message: deleted})
	del := awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.MessageDeleted); return ok }).(domain.MessageDeleted)
	if del.ConvID != "conv-1" || del.MessageID != msg.GetMessageID() {
		t.Fatalf("MessageDeleted: %+v", del)
	}
}

func TestConversationEventUpdates(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.push(&gmproto.Conversation{ConversationID: "conv-9", Name: "New thread", Unread: true, LastMessageTimestamp: fakeBaseMicro})
	got := awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.ConversationUpdated); return ok }).(domain.ConversationUpdated)
	if got.Conversation.ID != "conv-9" || !got.Conversation.Unread {
		t.Fatalf("ConversationUpdated: %+v", got)
	}
}

func TestEventsFromOldInstanceAreDropped(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.mu.Lock()
	stale := ph.handlers[0] // the pairing instance
	ph.mu.Unlock()
	stale(&gmproto.RevokePairData{})
	ph.push(&events.AuthTokenRefreshed{}) // a marker from the live instance
	ev := awaitEvent(t, c, func(ev domain.Event) bool {
		_, session := ev.(domain.SessionChanged)
		return session || isState(domain.StateUnpaired)(ev)
	})
	if _, ok := ev.(domain.SessionChanged); !ok {
		t.Fatal("an event from the disconnected pairing instance was handled")
	}
}

func isMessageReceived(ev domain.Event) bool { _, ok := ev.(domain.MessageReceived); return ok }

// #20: a pin made on the phone arrives with the conversation (list or event).
func TestPhonePinArrivesOnConversationEvent(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.push(&gmproto.Conversation{ConversationID: "conv-1", Name: "Alex Example", Pinned: true, LastMessageTimestamp: fakeBaseMicro})
	got := awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.ConversationUpdated); return ok }).(domain.ConversationUpdated)
	if !got.Conversation.Pinned {
		t.Fatal("ConversationUpdated lost the phone's pin")
	}
}
