package domain

import "errors"

// Errors every Messenger returns, wrapped or as is; test with errors.Is.
var (
	// ErrNotPaired: the operation needs a session and there is none.
	ErrNotPaired = errors.New("not paired")
	// ErrNotConnected: the operation needs Connect to have succeeded.
	ErrNotConnected = errors.New("not connected")
	// ErrConversationNotFound: no conversation has that ID.
	ErrConversationNotFound = errors.New("conversation not found")
	// ErrInvalidArgument: an argument failed validation (empty text, bad limit).
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrSendFailed: the message could not be sent.
	ErrSendFailed = errors.New("send failed")
	// ErrClosed: Close was called.
	ErrClosed = errors.New("messenger closed")
	// ErrSessionRevoked: the phone or Google rejected the session (unpaired
	// from the phone, keys or credentials rejected). Re-pair; the app deletes
	// the saved session (docs/architecture.md §7, delete matrix).
	ErrSessionRevoked = errors.New("session revoked")
	// ErrSessionCorrupt: the saved session could not be parsed. The app
	// deletes it and re-pairs (R-KC-6).
	ErrSessionCorrupt = errors.New("session corrupt")
	// ErrProtocol: the backend failed for another reason. The wrapped text is
	// an error class only, never a raw response (R-LG-2).
	ErrProtocol = errors.New("protocol error")
)
