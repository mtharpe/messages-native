package cache

import (
	"time"

	"messages-native/internal/domain"
)

// Store is the message cache contract (docs/architecture.md §6). Both the
// bbolt store and the memory store implement it, and pass the same tests.
// Methods are safe for concurrent use but do disk I/O and may wait for a
// compaction: never call them on the UI goroutine. Arguments are validated:
// an empty ID or a non-positive limit is domain.ErrInvalidArgument.
//
// Errors: ErrCacheUnavailable from any call (an I/O error, or a recovered
// panic, which the next Open double-checks) means memory mode for this
// launch, file kept. ErrClosed from a store the caller did not close means
// the file could not be reopened after a compaction: memory mode too.
// Only Open returns ErrCorrupt (the caller preserves the file in memory mode).
type Store interface {
	// UpsertConversations stores conversations by ID, replacing older copies.
	UpsertConversations(convs []domain.Conversation) error
	// Conversations returns up to limit conversations, most recent activity first.
	Conversations(limit int) ([]domain.Conversation, error)
	// UpsertMessages stores messages by ID in one conversation. A message whose
	// ConvID is set must match convID.
	UpsertMessages(convID string, msgs []domain.Message) error
	// Messages returns one page, newest first, of the messages strictly before
	// the cursor; a nil before means the newest page. The cursor is exclusive
	// on the exact (timestamp, ID) pair, so messages sharing a timestamp are
	// never skipped or repeated across pages. Pass domain.RefOf(last message).
	Messages(convID string, before *domain.MessageRef, limit int) ([]domain.Message, error)
	// Newer returns up to limit messages strictly after the cursor, oldest
	// first: the page just newer than a window whose newest messages were
	// dropped. The cursor is exact like Messages'; after must not be nil.
	Newer(convID string, after *domain.MessageRef, limit int) ([]domain.Message, error)
	// Message returns one cached message by ID (ok false when absent).
	Message(convID, msgID string) (domain.Message, bool, error)
	// ReplaceTmpID re-keys the optimistic message tmpID as realID (keeping
	// TmpID). If realID is already cached, the tmp copy is dropped. A missing
	// tmpID is not an error.
	ReplaceTmpID(convID, tmpID, realID string) error
	// DeleteMessage removes one message; a missing one is not an error.
	DeleteMessage(convID, msgID string) error
	// EnqueueOutbox appends an item, or replaces the item with the same ID in
	// place (same FIFO position), e.g. to count an attempt.
	EnqueueOutbox(item domain.OutboxItem) error
	// Outbox returns every queued item in FIFO order.
	Outbox() ([]domain.OutboxItem, error)
	// RemoveOutbox removes one item; a missing one is not an error. It does
	// not trigger a compaction (the text is in the message record); to drop
	// an unsent message for good, also call DeleteMessage.
	RemoveOutbox(id string) error
	// PinOverrides returns the local pin overrides (ADR §12), any order.
	PinOverrides() ([]PinOverride, error)
	// SetPinOverride records an override; Inherit removes it.
	SetPinOverride(convID string, state PinState, at time.Time) error
	// Avatar returns the cached photo of a participant (docs/architecture.md
	// §13.4); ok false when none is cached. An empty JPEG is "no photo". A
	// record that does not open is dropped and reported as absent. The
	// memory store keeps no photos (the Controller's LRU does): always absent.
	Avatar(participantID string) (Avatar, bool, error)
	// PutAvatar stores the photo record of a participant: jpeg is our own
	// thumbnail (avatar.Process), empty for "no photo". The record is padded
	// to one fixed size; a photo that does not fit is stored as "no photo",
	// never truncated. Memory store: no-op.
	PutAvatar(participantID string, jpeg []byte, fetchedAt time.Time) error
	// BindPhone ties the cache to the paired phone. The first call records it;
	// a later call with another device ID returns ErrPhoneChanged and writes
	// nothing, and the caller must shred the key and wipe (R-CA-9).
	BindPhone(phoneDeviceID string) error
	// Maintain applies the caps (eviction) and compacts when needed. The caller
	// runs it in the background after the first paint (§11.4, R-CA-8).
	Maintain() error
	// Wipe drops all data and deletes the cache directory. The caller shreds
	// the key FIRST (R-CA-7). The store is closed afterwards.
	Wipe() error
	// Close releases the store; later calls return ErrClosed.
	Close() error
	// OnUnavailable registers fn, called at most once if the store stops
	// working for the rest of this launch (bbolt: cache.db could not be
	// reopened after maintenance), so the owner can switch to memory. fn is
	// called synchronously, with no store lock held: by OnUnavailable itself
	// if the store is already lost, otherwise at the end of the Maintain
	// call that lost it, on that call's goroutine (possibly the store's own
	// background maintenance). fn must return quickly and must not call into
	// this store synchronously (Close waits for background maintenance):
	// hand the work to another goroutine. The memory store ignores fn.
	OnUnavailable(fn func())
}
