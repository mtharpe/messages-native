package session

// CacheKeySize is the length of the cache master key, in bytes (AES-256).
const CacheKeySize = 32

// CacheKeyStore keeps the master key of the encrypted message cache in its own
// keychain entry, separate from the session (docs/architecture.md §11.2,
// docs/security.md R-AR-2). The key is never derived from the session, never
// written to a file and never logged.
type CacheKeyStore interface {
	// Load returns the saved key, ErrNotFound when it is definitely gone,
	// ErrUnavailable when the keyring cannot be used, or ErrCorrupt when the
	// saved value is not a key. The caller needs Load to apply the wipe rules:
	// only ErrNotFound with a cache file present means "wipe" (ADR §11.6, F7).
	Load() ([]byte, error)
	// LoadOrCreate returns the saved key, or creates one when there is none.
	// A new key is returned only after the keychain write succeeded; a
	// transient error never creates a key over an existing one.
	LoadOrCreate() ([]byte, error)
	// Delete crypto-shreds the cache; deleting a missing key is not an error.
	// Any other failure is returned and must be reported (R-CA-7).
	Delete() error
}
