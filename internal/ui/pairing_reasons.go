package ui

import (
	"context"
	"errors"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// errBadEmoji: the emoji failed validPairingEmoji, so the attempt was stopped.
var errBadEmoji = errors.New("pairing emoji cannot be shown")

// failureReasons maps a failed attempt to its reason class (ADR §14.6). Error
// text is never shown: only these classes (R-GA-10). Order matters only for
// errors wrapping several sentinels.
var failureReasons = []struct {
	err  error
	text string
}{
	{domain.ErrWrongEmoji, failWrongEmoji},
	{domain.ErrPairingTimeout, failTimedOut},
	{domain.ErrCookiesRejected, failCookiesRefused},
	{domain.ErrPhoneUnreachable, failPhoneAway},
	{domain.ErrNoPhoneOnAccount, failNoPhone},
	{domain.ErrPairingCancelled, failDeclined},
	// A FetchConfig timeout arrives as a raw context.DeadlineExceeded: it is
	// the network being slow, not the user cancelling (protocol-engineer).
	{context.DeadlineExceeded, failNetwork},
	{domain.ErrNotConnected, failNetwork},
	{errBadEmoji, failBadEmoji},
	{view.ErrNoPairingAttempt, attemptsUsedUp},
}

// failureText is the reason class of a failed attempt.
func failureText(err error) string {
	for _, r := range failureReasons {
		if errors.Is(err, r.err) {
			return r.text
		}
	}
	return failUnknown
}

// userCancelled reports an attempt the user (or closing the app) ended: no
// error is shown for it.
func userCancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrClosed)
}

// noAttemptsLine reports the failures that need no attempts line: the attempt
// was stopped here, or the backend holds no sign-in any more.
func noAttemptsLine(err error) bool {
	return errors.Is(err, errBadEmoji) || errors.Is(err, view.ErrNoPairingAttempt)
}

// pasteReasons maps StartGaiaPairing's paste errors to their text.
var pasteReasons = []struct {
	err  error
	text string
}{
	{view.ErrPasteEmpty, pasteEmptyText},
	{view.ErrPasteTooLarge, pasteTooLargeText},
	{view.ErrPasteNotJSONObject, pasteNotObjectText},
	{view.ErrPasteNoCookieHeader, pasteNoCookieText},
}

// pasteErrorText is why a paste could not be read; never the paste itself.
func pasteErrorText(err error) string {
	for _, r := range pasteReasons {
		if errors.Is(err, r.err) {
			return r.text
		}
	}
	return pasteUnreadableText
}
