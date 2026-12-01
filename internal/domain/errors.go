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
	// ErrWrongEmoji: Google-account pairing; the user tapped another emoji on
	// the phone. A retry is a new StartGaiaPairing call.
	ErrWrongEmoji = errors.New("wrong emoji tapped on the phone")
	// ErrCookiesRejected: Google refused the pasted cookies (signed out,
	// expired, wrong or not allowed account). Paste them again.
	ErrCookiesRejected = errors.New("google account cookies rejected")
	// ErrNoPhoneOnAccount: no phone with Google Messages on this Google
	// account, or the paired phone is gone from it.
	ErrNoPhoneOnAccount = errors.New("no phone with google messages on this account")
	// ErrPhoneUnreachable: the phone did not answer the pairing request
	// (inactive for over 48 h, or not responding).
	ErrPhoneUnreachable = errors.New("phone unreachable")
	// ErrPairingCancelled: the user declined on the phone ("this is not me").
	ErrPairingCancelled = errors.New("pairing declined on the phone")
	// ErrPairingTimeout: the emoji was not tapped in time.
	ErrPairingTimeout = errors.New("pairing timed out")
	// ErrProtocol: the backend failed for another reason. The wrapped text is
	// an error class only, never a raw response (R-LG-2).
	ErrProtocol = errors.New("protocol error")
)
