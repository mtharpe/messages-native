package config

import "time"

// Encrypted message cache (docs/architecture.md §11.3, §11.4).
const (
	// CacheDirName is the directory under os.UserCacheDir() that holds the cache.
	CacheDirName = "messages-native"
	// CacheFileName is the bbolt file inside CacheDirName.
	CacheFileName = "cache.db"
	// CacheMaxConversations caps the cached conversations (most recent kept).
	CacheMaxConversations = 200
	// CacheMaxMessagesPerConversation caps each conversation (newest kept).
	CacheMaxMessagesPerConversation = 2000
	// CacheSoftCapBytes is the soft cap on live cache data.
	CacheSoftCapBytes = 128 << 20
	// CacheEvictEveryWrites runs eviction in the background after this many writes.
	CacheEvictEveryWrites = 500
	// CacheEvictHeadroomPercent: when a cap is exceeded, eviction trims this
	// much below it, so eviction (and the compaction it triggers) is rare
	// instead of running for every new message once the cache is full.
	CacheEvictHeadroomPercent = 10
	// CacheOpenTimeout bounds the wait for bbolt's file lock; a second
	// instance holding it means memory mode, never a wipe (security F10).
	CacheOpenTimeout = time.Second
)
