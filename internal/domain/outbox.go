package domain

import "time"

// OutboxItem is a message composed while not Ready, kept (sealed) in the cache
// until it is sent (docs/architecture.md §11.5).
type OutboxItem struct {
	ID        string
	ConvID    string
	Text      string
	CreatedAt time.Time
	// Attempts counts send attempts; > 0 with no known outcome means the app
	// stopped mid-send, so the item is checked, never re-sent automatically.
	Attempts int
	// TmpID identifies the send, to find it among fetched messages after a crash.
	TmpID string
	// PairingHash ties the item to the pairing it was queued under; items from
	// another pairing are dropped (security F9).
	PairingHash string
}
