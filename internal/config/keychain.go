package config

// Keychain entries (docs/architecture.md §6, §8, §11.2). Both live under the
// service KeychainService; each account name is a separate entry, so the
// cache key can be shredded without touching the session.
const (
	// KeychainService is the keychain service every entry is stored under.
	KeychainService = AppID
	// KeychainSessionAccount holds the libgm session blob (AuthData).
	KeychainSessionAccount = "session"
	// KeychainCacheKeyAccount holds the 32-byte master key of the message cache.
	KeychainCacheKeyAccount = "cache-key"
)
