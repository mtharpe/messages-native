package cache

import "errors"

// Errors returned by Open and the stores; test with errors.Is. None of them
// carries content: only the class reaches logs (docs/security.md R-CA-6).
var (
	// ErrCorrupt: the file cannot be trusted (key-check failure, or a bbolt
	// format, checksum or version error). The caller preserves the file until
	// explicit purge or verified migration because key mismatch is ambiguous.
	ErrCorrupt = errors.New("cache corrupt")
	// ErrCacheUnavailable: the file cannot be used right now (lock held by a
	// second instance, permissions, disk full, I/O). The caller runs in memory
	// mode for this launch and leaves the file untouched (security F10).
	ErrCacheUnavailable = errors.New("cache unavailable")
	// ErrPhoneChanged: the cache belongs to another paired phone.
	ErrPhoneChanged = errors.New("cache bound to another phone")
	// ErrClosed: the store was closed or wiped.
	ErrClosed = errors.New("cache closed")
)

// classError wraps a class with the operation, never the cause's text.
type classError struct {
	op   string
	kind error
}

func (e *classError) Error() string { return "cache " + e.op + ": " + e.kind.Error() }
func (e *classError) Unwrap() error { return e.kind }

func errClass(op string, kind error) error { return &classError{op: op, kind: kind} }

// errPanicked marks a panic recovered inside a transaction.
var errPanicked = errors.New("panic in cache transaction")

// recoverPanic turns a panic into ErrCacheUnavailable (memory mode for this
// launch), never ErrCorrupt: the panic may be a bug in our own code, and a
// code bug must never destroy the user's history or outbox (ADR §11.6).
// onPanic then records a "check pending" flag, so the next Open runs an
// integrity check; the caller preserves a rejected file. bbolt rolls
// its transaction back in a defer, so no lock is left held. Use it as
// `defer recoverPanic(op, &err, s.markCheckPending)` with a named error
// result. The panic value is dropped, never logged (it could quote data).
func recoverPanic(op string, err *error, onPanic func()) {
	if recover() != nil {
		*err = errClass(op, ErrCacheUnavailable)
		if onPanic != nil {
			onPanic()
		}
	}
}
