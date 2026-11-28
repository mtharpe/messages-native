package domain

import "time"

// MessageRef points at a message for paging: FetchMessages returns the
// messages older than it. Both fields are needed (libgm pages by ID and time).
type MessageRef struct {
	ID        string
	Timestamp time.Time
}

// RefOf returns the paging reference of a message.
func RefOf(msg Message) *MessageRef {
	return &MessageRef{ID: msg.ID, Timestamp: msg.Timestamp}
}
