package domain

import "context"

// Messenger is the port the app depends on (docs/architecture.md §6).
// internal/gmclient implements it over libgm and internal/fake in memory.
// Every implementation must pass internal/messengertest.
//
// Methods are safe for concurrent use. The Events channel is buffered; the
// consumer must keep draining it, and it is closed by Close. Never call a
// Messenger method from the goroutine that drains Events: when the buffer is
// full, the method waits for that same goroutine to read, and blocks until
// Close. Hand the work to another goroutine instead.
type Messenger interface {
	// StartPairing starts QR pairing. The channel yields QR codes (refreshed),
	// then exactly one PairingSucceeded or PairingFailed, then closes.
	// Cancelling ctx stops pairing.
	StartPairing(ctx context.Context) (<-chan PairingUpdate, error)
	// StartGaiaPairing pairs through the Google account (docs/architecture.md
	// §14) with the cookies the user pasted. The implementation keeps its own
	// copy; the caller clears its copy. The channel yields one PairingEmoji,
	// then exactly one PairingSucceeded or PairingFailed, then closes. A retry
	// is a new call (a new emoji). This is the first network use (R-CO-1).
	// Cancelling ctx stops pairing.
	StartGaiaPairing(ctx context.Context, cookies GoogleCookies) (<-chan PairingUpdate, error)
	// Connect opens the connection with the current session (ErrNotPaired
	// without one). State changes arrive as ConnStateChanged events. While
	// Paused it refuses with ErrInvalidArgument: only UseHere leaves Paused
	// (R-MM-3). The app calls it right after pairing, never at launch (§15.3).
	Connect(ctx context.Context) error
	// UseHere takes the single active session for this device. Connected: it
	// re-claims it (SetActiveSession). Not connected with a session (Paused,
	// or a launch that never connected): it is the take-over. It emits
	// StateTakingOver, connects, and returns once connected. StateReady
	// follows when the phone confirms, or StateActiveElsewhere with
	// CauseTakeOverFailed after config.TakeOverTimeout. ErrNotPaired without
	// a session. It is the only way out of Paused (R-MM-3).
	UseHere(ctx context.Context) error
	// ListConversations returns at most limit conversations (limit > 0),
	// most recent activity first.
	ListConversations(ctx context.Context, limit int) ([]Conversation, error)
	// FetchMessages returns one page of at most limit messages (limit > 0),
	// oldest first: the newest page when before is nil, otherwise the
	// messages just older than before.
	FetchMessages(ctx context.Context, convID string, before *MessageRef, limit int) ([]Message, error)
	// SendText sends text (non-empty) under tmpID, which the caller made with
	// NewTmpID (any other format: ErrInvalidArgument). MessageStatusChanged
	// events and the MessageReceived echo carry that tmpID, and they may
	// arrive before SendText returns. A Failed message may be retried under
	// the same tmpID (the outbox keeps it for crash dedup): its statuses
	// start again at Sending. An error wrapping a context error means the
	// outcome is unknown (no Failed status is reported).
	SendText(ctx context.Context, convID, tmpID, text string) error
	// Events returns the event channel. It is the same channel on every call.
	Events() <-chan Event
	// SessionBlob returns the serialized session for the keychain
	// (ErrNotPaired without one). It is a secret: never log it. Unlike the
	// other methods it still answers after Close, which brings the session up
	// to date (rotated Google cookies, R-GA-6): save it once more after Close.
	SessionBlob() (SessionData, error)
	// PairedPhoneID returns a stable, non-secret ID of the paired phone
	// (ErrNotPaired without a session). It survives token refreshes and
	// reconnects and changes only when a different phone is paired. It is a
	// hash, never the phone's raw identifier; still, log it only redacted.
	PairedPhoneID() (string, error)
	// ParticipantThumbnails asks the phone for contact photos
	// (docs/architecture.md §13.2). At most config.AvatarBatchSize IDs, none
	// empty (otherwise ErrInvalidArgument, before any network use); no IDs is
	// an empty answer. The map holds raw, untrusted image bytes for the IDs
	// that have a photo; a missing or empty entry means "no photo". Every
	// implementation drops any entry larger than config.AvatarMaxInputBytes
	// and any entry for an ID that was not requested (R-IN-5). The bytes are
	// the caller's to keep or clear.
	ParticipantThumbnails(ctx context.Context, participantIDs []string) (map[string][]byte, error)
	// Unpair removes this device from the phone and drops the session.
	Unpair(ctx context.Context) error
	// Close releases resources and closes Events. It is idempotent; other
	// methods then return ErrClosed.
	Close() error
}
