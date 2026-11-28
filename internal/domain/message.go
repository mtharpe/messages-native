package domain

import "time"

// MessageStatus is the delivery state of a message.
type MessageStatus int

const (
	// StatusSending: an outgoing message not yet accepted by the phone.
	StatusSending MessageStatus = iota
	// StatusSent: the phone accepted the outgoing message.
	StatusSent
	// StatusDelivered: the recipient received it (incoming messages start here).
	StatusDelivered
	// StatusFailed: sending failed; the user can retry.
	StatusFailed
	// StatusQueued: composed while not Ready; waits in the outbox (ADR §11.5).
	StatusQueued
	// StatusUnconfirmed: the send's outcome is unknown (a crash or timeout
	// mid-send) and the phone does not show it: it may already have been
	// sent. Like Failed, only the user resends or deletes it (ADR §11.5).
	StatusUnconfirmed
)

var messageStatusNames = map[MessageStatus]string{
	StatusSending:     "Sending",
	StatusSent:        "Sent",
	StatusDelivered:   "Delivered",
	StatusFailed:      "Failed",
	StatusQueued:      "Queued",
	StatusUnconfirmed: "Unconfirmed",
}

func (s MessageStatus) String() string {
	if name, ok := messageStatusNames[s]; ok {
		return name
	}
	return "Unknown"
}

// IsFinal reports whether no further status change is expected.
func (s MessageStatus) IsFinal() bool {
	return s == StatusDelivered || s == StatusFailed
}

// Message is one text message in a conversation. ID is stable across
// sessions, so a cache can upsert by it. TmpID is set on messages this client
// sent, and links the optimistic message to the one the phone confirms.
type Message struct {
	ID         string
	TmpID      string
	ConvID     string
	SenderID   string
	SenderName string
	Text       string
	Timestamp  time.Time
	FromMe     bool
	Status     MessageStatus
}
