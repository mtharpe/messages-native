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

// MachineBindingLabel keys the HMAC that binds a saved session to this
// machine (docs/security.md R-MM-2). Changing it makes every saved session
// foreign: never change it without a migration.
const MachineBindingLabel = "dev.messagesnative.app/machine/v1"
