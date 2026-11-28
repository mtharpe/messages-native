package session

import "fmt"

// CacheKeySize is the length of the cache master key, in bytes (AES-256).
const CacheKeySize = 32

// CacheKey is the cache master key. Every formatting path prints
// "[redacted]" (R-LG-5); it converts to []byte implicitly for cache.Open.
type CacheKey []byte

func (CacheKey) String() string   { return redactedText }
func (CacheKey) GoString() string { return redactedText }

// Format makes every verb print the placeholder.
func (CacheKey) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redactedText)) }

// MarshalText keeps the bytes out of JSON and text encoders.
func (CacheKey) MarshalText() ([]byte, error) { return []byte(redactedText), nil }

const redactedText = "[redacted]"

// CacheKeyStore keeps the master key of the encrypted message cache in its own
// keychain entry, separate from the session (docs/architecture.md §11.2,
// docs/security.md R-AR-2). The key is never derived from the session, never
// written to a file and never logged.
type CacheKeyStore interface {
	// Load returns the saved key, ErrNotFound when it is definitely gone,
	// ErrUnavailable when the keyring cannot be used, or ErrCorrupt when the
	// saved value is not a key. The caller needs Load to apply the wipe rules:
	// only ErrNotFound with a cache file present means "wipe" (ADR §11.6, F7).
	Load() (CacheKey, error)
	// LoadOrCreate returns the saved key, or creates one when there is none.
	// A new key is returned only after the keychain write succeeded; a
	// transient error never creates a key over an existing one.
	LoadOrCreate() (CacheKey, error)
	// Delete crypto-shreds the cache; deleting a missing key is not an error.
	// Any other failure is returned and must be reported (R-CA-7).
	Delete() error
}
