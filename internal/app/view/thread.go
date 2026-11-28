package view

import "messages-native/internal/domain"

// ThreadWindow is the part of a thread held in RAM, oldest message first.
type ThreadWindow struct {
	Messages []domain.Message
	// HasOlder: older messages exist in the cache or on the phone.
	HasOlder bool
	// HasNewer: newer messages were dropped from the window to cap RAM.
	HasNewer bool
	// Loading: a page fetch is in flight.
	Loading bool
}
