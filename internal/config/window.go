package config

import "time"

// RAM window over the cache and paging (docs/architecture.md §11.7).
const (
	// WindowMaxMessages caps the decrypted messages held per thread.
	WindowMaxMessages = 200
	// WindowThreads is the number of threads kept in RAM (LRU, open one included).
	WindowThreads = 3
	// PageSize is one page of messages, from the cache or the phone.
	PageSize = 50
	// SyncConversations is how many conversations a reconnect refreshes.
	SyncConversations = 25
	// PrefetchConversations is how many recent threads a reconnect prefetches.
	PrefetchConversations = 10
	// MaxPinned is the size of the pinned header (ADR §12).
	MaxPinned = 6
	// MemoryLimitBytes is the soft limit given to debug.SetMemoryLimit.
	MemoryLimitBytes = 100 << 20
	// GCPercent replaces the default GOGC of 100: the heap grows to about
	// 1.5x the live data before a GC instead of 2x (#25).
	GCPercent = 50
)

// Network timing of the app controller.
const (
	// UnpairTimeout bounds the best-effort unpair at logout (R-KC-5).
	UnpairTimeout = 5 * time.Second
	// ReconnectMinDelay and ReconnectMaxDelay bound the Connect retry backoff
	// after a network or server error.
	ReconnectMinDelay = 2 * time.Second
	ReconnectMaxDelay = time.Minute
	// RequestTimeout bounds one phone request (list, fetch, send).
	RequestTimeout = 30 * time.Second
	// MaintainDelay lets the first paint happen before cache maintenance.
	MaintainDelay = 3 * time.Second
	// IdleReleaseAfter: once nothing happened for this long, freed memory is
	// handed back to the OS (once per idle period, see memtrim.Release). It
	// costs one GC of a few ms; activity is Controller changes plus
	// Controller.Touch from the UI's key and scroll handlers. If typing jank is
	// ever reported, raise this first (#25 review L1).
	IdleReleaseAfter = 2 * time.Second
	// IdleReleaseCheck is how often the idle release looks.
	IdleReleaseCheck = time.Second
)

// Outbox rules (docs/architecture.md §11.5, docs/security.md R-CA-9).
const (
	// OutboxMaxAge: an item queued longer ago than this is never sent
	// automatically; it turns Failed (Resend or Delete).
	OutboxMaxAge = 24 * time.Hour
	// OutboxMaxRetries: sends refused before reaching the phone (not
	// connected) are retried on later reconnects, then the item turns Failed.
	OutboxMaxRetries = 3
	// UnknownOutcomeGrace: after a send times out, wait this long before
	// looking for its tmp ID on the phone, which may store it a bit later.
	UnknownOutcomeGrace = 30 * time.Second
)
