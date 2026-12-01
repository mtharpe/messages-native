package session

import "errors"

// Errors returned by SecretStore and CacheKeyStore; test with errors.Is.
// None of them ever carries the stored bytes (docs/security.md R-KC-6, R-LG-2).
var (
	// ErrNotFound: nothing is saved (unpaired, or the cache key is gone).
	ErrNotFound = errors.New("keychain entry not found")
	// ErrUnavailable: the keyring cannot be used right now (no Secret Service,
	// locked, access declined, D-Bus down). It is transient: never delete,
	// wipe or re-pair silently on it (R-KC-3, security F7).
	ErrUnavailable = errors.New("keyring unavailable")
	// ErrCorrupt: the saved value cannot be decoded. Only this error allows
	// the caller to delete the entry and re-pair (R-KC-6).
	ErrCorrupt = errors.New("keychain entry corrupt")
	// ErrTooLarge: the encoded value exceeds what every keychain backend accepts.
	ErrTooLarge = errors.New("keychain value too large")
	// ErrForeign: a saved session belongs to another machine (a synced
	// password database, a Migration Assistant copy, a restored backup) or
	// predates the machine binding. It is never used and never deleted: a
	// delete could sync back and unpair the other machine (R-MM-2, F16).
	ErrForeign = errors.New("keychain session belongs to another machine")
	// ErrEmptyBlob: Save was called with no data.
	ErrEmptyBlob = errors.New("empty session blob")
)

// storeError wraps one of the errors above with the operation and the Go type
// of the backend cause. It keeps the cause's text out on purpose: backend
// messages are not ours and could quote data (R-LG-2: log classes, not text).
type storeError struct {
	op        string
	kind      error
	causeType string
}

func (e *storeError) Error() string {
	if e.causeType == "" {
		return "keychain " + e.op + ": " + e.kind.Error()
	}
	return "keychain " + e.op + ": " + e.kind.Error() + " (" + e.causeType + ")"
}

func (e *storeError) Unwrap() error { return e.kind }
