package view

import (
	"context"
	"image"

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
	// Pinned is the pinned header (docs/architecture.md §12): phone pins
	// (minus local unpins) in list order, then local pins by pin time, at
	// most config.MaxPinned. Conversations still lists them all; the view
	// leaves these out of the list below the header.
	Pinned() []domain.Conversation
	// IsLocalPin reports a conversation pinned on this computer only (the
	// phone's pin cannot be changed from here).
	IsLocalPin(convID string) bool
	// Avatar is the conversation's contact photo, a config.AvatarSide square
	// already decoded from our own re-encoded JPEG (docs/architecture.md
	// §13.5), or nil to show initials. It never blocks: a miss queues a load
	// and AvatarChanged follows if a photo arrives. Groups, non-contacts and
	// "no photo" always return nil. Call it only for visible cells (pins
	// always; list rows only when config.AvatarsInList), since every call
	// marks the conversation as wanted.
	Avatar(convID string) image.Image
	// PendingOutbox counts the outbox items not yet sent (Queued or Failed):
	// Logout and ClearCache would lose them, and the UI says so first.
	PendingOutbox() int

	// Subscribe registers l and returns a function that removes it. l may be
	// called from any goroutine and must not block.
	Subscribe(l Listener) (unsubscribe func())

	// StartPairing starts QR pairing. It is called only when the user clicks
	// "Connect" on the consent screen: nothing may touch the network before.
	// The channel yields QR codes, then one PairingSucceeded or
	// PairingFailed, then closes. Cancelling ctx stops pairing. The Backend
	// never keeps or logs the QR (docs/security.md R-QR-1).
	StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error)
	// StartGaiaPairing reads the pasted cookies and starts the first
	// Google-account pairing attempt (gaia.go has the flow). It is called only
	// from the paste screen's Connect, after the consent screen: nothing may
	// touch the network before (R-CO-1). paste is zeroed before it returns,
	// whatever the outcome; the error is a paste problem only, and attempt
	// failures arrive on the channel. Cancelling ctx cancels the attempt and
	// drops the cookies. It replaces any pairing in progress.
	StartGaiaPairing(ctx context.Context, paste []byte) (GaiaPaste, <-chan GaiaUpdate, error)
	// RetryGaiaPairing starts the next attempt with the cookies still held
	// (a new emoji), or returns ErrNoPairingAttempt, or ErrPairingInProgress
	// while an attempt is still running (call it from the Failed screen).
	RetryGaiaPairing(ctx context.Context) (<-chan GaiaUpdate, error)
	// CancelGaiaPairing stops any attempt and drops the held cookies.
	CancelGaiaPairing()
	// UseHere reclaims the web session after StateActiveElsewhere.
	UseHere()
	// Reconnect retries the connection after StateError, which the client
	// does not recover from by itself.
	Reconnect()

	// OpenConversation loads the newest page of a thread into its window
	// (from the cache first, then from the phone) and marks it as the open one.
	OpenConversation(convID string)
	// LoadOlder extends the window with one older page; it may drop the
	// newest messages to stay under the RAM cap (then HasNewer turns true).
	LoadOlder(convID string)
	// LoadNewer is the reverse of LoadOlder, used when HasNewer is true.
	LoadNewer(convID string)

	// Send synchronously accepts text into the outbox when paired and active.
	// It returns false without changing the outbox when input is invalid,
	// the app is paused/unpaired/closing, or the enqueue fails. The caller
	// clears its draft only on true. Network delivery remains asynchronous.
	Send(convID, text string) bool
	// SetPinned pins or unpins on this computer only (a local override kept
	// sealed in the cache); asking for the phone's own state drops the
	// override. A list change follows as ConversationsChanged.
	SetPinned(convID string, pinned bool)
	// Resend retries a Failed message, identified by its tmp ID.
	Resend(convID, tmpID string)
	// DeleteFailed drops a Failed message from the outbox and the window.
	DeleteFailed(convID, tmpID string)

	// Logout unpairs (best effort), then shreds the cache key, wipes the
	// cache, deletes the session and clears memory (ADR §7). Status turns
	// unpaired and the window returns to the pairing screen. When Unpair
	// failed (offline), the wipe still happens and BannerUnpairFailed is set
	// until the next successful pairing (R-KC-5).
	Logout()
	// ClearCache shreds the cache key and wipes the cache, keeping the
	// session; the next sync rebuilds it (ADR §11.6).
	ClearCache()
}
