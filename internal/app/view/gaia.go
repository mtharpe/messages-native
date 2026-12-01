package view

import (
	"errors"
	"time"

	"messages-native/internal/domain"
	"messages-native/internal/gaiacookies"
)

// Google-account (Gaia) pairing, docs/architecture.md §14.6. The screens are
// Consent → Paste → Connecting → Emoji → Paired | Failed (retry):
//
//   - Consent: GaiaConsentText, then "Continue" enables the paste field. No
//     Backend call; nothing touches the network (R-CO-1, R-GA-4).
//   - Paste → Connect: StartGaiaPairing(ctx, paste). The Backend zeroes paste
//     before it returns. An error is a paste problem (the Err… values below);
//     GaiaPaste says "Found of Total cookies found" and, with
//     ErrCookiesMissing, the missing names.
//   - Connecting: until the first GaiaUpdate. Cancel = cancel ctx.
//   - Emoji: GaiaUpdate{Step: PairingEmoji}: show Emoji large, count down to
//     Deadline. Cancel = cancel ctx.
//   - Paired: GaiaUpdate{Step: PairingSucceeded}; Status turns Paired.
//   - Failed: GaiaUpdate{Step: PairingFailed}: a reason from Err (errors.Is
//     on the domain sentinels), and "Try again" only while AttemptsLeft > 0,
//     which calls RetryGaiaPairing (a new emoji). With AttemptsLeft == 0 the
//     cookies are gone: back to Paste.
//
// Leaving the flow (Back, window close) calls CancelGaiaPairing, which drops
// the held cookies. Every channel yields at most one PairingEmoji, then one
// PairingSucceeded or PairingFailed, then closes.

// GaiaPaste is the outcome of reading a paste: names and counts only, never a
// value.
type GaiaPaste struct {
	// Found is how many allow-listed cookies were read.
	Found int
	// Total is the size of the allow-list (config.GaiaCookieNames).
	Total int
	// Missing lists the required cookies not found, by name. When it is not
	// empty, StartGaiaPairing returns ErrCookiesMissing and starts nothing.
	Missing []string
}

// GaiaUpdate is one step of a Gaia pairing attempt.
type GaiaUpdate struct {
	// Step is PairingEmoji, PairingSucceeded or PairingFailed.
	Step domain.PairingStep
	// Emoji (PairingEmoji only) is the picture to tap on the phone. Draw it
	// with local fonts or bundled glyphs, never fetch an image, never log it
	// (R-GA-9).
	Emoji string
	// Deadline (PairingEmoji only) is when the tap times out, for the
	// countdown (config.GaiaConfirmTimeout after the emoji arrived).
	Deadline time.Time
	// Err (PairingFailed only) says why: domain.ErrWrongEmoji,
	// ErrPairingTimeout, ErrCookiesRejected (sign in again and paste new
	// cookies), ErrPhoneUnreachable, ErrNoPhoneOnAccount,
	// ErrPairingCancelled (declined on the phone), context.Canceled (the
	// user cancelled), or another error (show a generic "could not connect":
	// network, protocol). Its text never holds a cookie.
	Err error
	// AttemptsLeft (PairingFailed only) is how many RetryGaiaPairing calls the
	// held cookies still allow. 0: the cookies were dropped; paste again.
	AttemptsLeft int
}

// Errors of StartGaiaPairing and RetryGaiaPairing. None quotes the paste.
var (
	// ErrPasteEmpty: nothing was pasted.
	ErrPasteEmpty = gaiacookies.ErrEmpty
	// ErrPasteTooLarge: the paste is over config.GaiaMaxPasteBytes.
	ErrPasteTooLarge = gaiacookies.ErrTooLarge
	// ErrPasteNotJSONObject: it looks like JSON but is not an object of strings.
	ErrPasteNotJSONObject = gaiacookies.ErrNotJSONObject
	// ErrPasteNoCookieHeader: no cookie argument found ("copy the config
	// request as cURL").
	ErrPasteNoCookieHeader = gaiacookies.ErrNoCookieHeader
	// ErrCookiesMissing: GaiaPaste.Missing names the required cookies absent.
	ErrCookiesMissing = errors.New("required google cookies missing")
	// ErrNoPairingAttempt: RetryGaiaPairing with no cookies held (none
	// pasted, attempts used up, cancelled, or paired).
	ErrNoPairingAttempt = errors.New("no pairing attempt left; paste the cookies again")
	// ErrPairingInProgress: RetryGaiaPairing while an attempt is still
	// running. Retry belongs to the Failed screen; the held cookies are kept.
	ErrPairingInProgress = errors.New("a pairing attempt is already running")
)
