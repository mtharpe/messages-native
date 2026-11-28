package session

import "messages-native/internal/domain"

// SecretStore persists the session blob. The keyring implementation is the
// only one used outside tests (docs/security.md R-KC-1): there is no file,
// env or preferences fallback of any kind (R-KC-2).
type SecretStore interface {
	// The blob is a domain.SessionData, which prints "[redacted]" (R-LG-5).
	//
	// Load returns the saved blob, ErrNotFound when there is none,
	// ErrUnavailable when the keyring cannot be used, or ErrCorrupt when the
	// saved value cannot be decoded. Load never deletes anything: the caller
	// decides, and only ErrCorrupt allows a Delete (R-KC-3, R-KC-6).
	Load() (domain.SessionData, error)
	// Save replaces the saved blob. It returns ErrUnavailable when the keyring
	// cannot be used, and ErrTooLarge when the encoded blob does not fit.
	Save(blob domain.SessionData) error
	// Delete removes the saved blob; deleting a missing blob is not an error.
	Delete() error
}
