package domain

// Event is anything a Messenger reports on its Events channel. The set is
// closed: only the types in this file implement it.
type Event interface {
	isEvent()
}

// MessageReceived carries a new or updated message, incoming or our own echo.
// IsReplay marks history replayed on reconnect: update the store, but never
// notify it as new.
type MessageReceived struct {
	Message  Message
	IsReplay bool
}

// MessageStatusChanged reports a delivery status change of a message.
// For a message this client sent, TmpID is the value SendText returned and
// MessageID is the phone's ID once known (empty while Sending).
type MessageStatusChanged struct {
	ConvID    string
	MessageID string
	TmpID     string
	Status    MessageStatus
}

// ConversationUpdated carries a new or changed conversation.
type ConversationUpdated struct {
	Conversation Conversation
}

// ConnStateChanged reports a new connection state. Cause classifies a
// failure (CauseNetwork means offline). Err is set for StateError and may
// explain StateUnpaired after a fatal error; it never carries raw error text.
type ConnStateChanged struct {
	State ConnState
	Cause ConnCause
	Err   error
}

// MessageDeleted means the phone deleted a message; the cache drops it.
type MessageDeleted struct {
	ConvID    string
	MessageID string
}

// SessionChanged means the session blob changed (pairing success, token
// refresh): call SessionBlob and save it to the keychain again.
type SessionChanged struct{}

func (MessageReceived) isEvent()      {}
func (MessageStatusChanged) isEvent() {}
func (ConversationUpdated) isEvent()  {}
func (ConnStateChanged) isEvent()     {}
func (SessionChanged) isEvent()       {}
func (MessageDeleted) isEvent()       {}
