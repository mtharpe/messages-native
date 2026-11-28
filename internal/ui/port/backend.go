package port

import (
	"context"

	"messages-native/internal/domain"
)

// Backend is what the views need from the Controller.
//
// Snapshot methods return copies and never block on the network: they read
// the in-RAM window over the cache. Action methods return at once and do
// their work on the Backend's own goroutines; their outcome shows up as a
// Change followed by new snapshots (a message turning Failed, a new Status).
type Backend interface {
	// Status is the connection state and the banners to show.
	Status() Status
	// Conversations is the list, most recent activity first.
	Conversations() []domain.Conversation
	// Thread is the in-RAM window of a conversation (empty if not opened).
	Thread(convID string) ThreadWindow

	// Subscribe registers l and returns a function that removes it. l may be
	// called from any goroutine and must not block.
	Subscribe(l Listener) (unsubscribe func())

	// StartPairing starts QR pairing. It is called only when the user clicks
	// "Connect" on the consent screen: nothing may touch the network before.
	// The channel yields QR codes, then one PairingSucceeded or
	// PairingFailed, then closes. Cancelling ctx stops pairing. The Backend
	// never keeps or logs the QR (docs/security.md R-QR-1).
	StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error)
	// UseHere reclaims the web session after StateActiveElsewhere.
	UseHere()

	// OpenConversation loads the newest page of a thread into its window
	// (from the cache first, then from the phone) and marks it as the open one.
	OpenConversation(convID string)
	// LoadOlder extends the window with one older page; it may drop the
	// newest messages to stay under the RAM cap (then HasNewer turns true).
	LoadOlder(convID string)
	// LoadNewer is the reverse of LoadOlder, used when HasNewer is true.
	LoadNewer(convID string)

	// Send sends text, or queues it in the outbox when not Ready. The
	// optimistic message appears in the window at once with status Sending
	// or Queued.
	Send(convID, text string)
	// Resend retries a Failed message, identified by its tmp ID.
	Resend(convID, tmpID string)
	// DeleteFailed drops a Failed message from the outbox and the window.
	DeleteFailed(convID, tmpID string)
}
