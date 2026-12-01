package ui

import (
	"fmt"
	"strings"
)

// Pairing screen strings (ADR §14.6). The consent, logout and session-ended
// texts are view constants (view.GaiaConsentText...), reviewed by security
// there: render them, do not reword them here.
const (
	consentTitle         = "Connect your phone"
	consentContinueLabel = "I understand, continue"

	pasteTitle = "Paste your Google sign-in"
	pasteSteps = "1. Open a private (incognito) browser window and go to messages.google.com.\n" +
		"2. Sign in with the Google account of your phone.\n" +
		"3. Open the developer tools (F12), choose the Network tab, then reload the page.\n" +
		"4. Find the request named \"config\", right-click it and choose Copy as cURL (under Copy or Copy Value).\n" +
		"5. Close the private window. Do not sign out: that would end this sign-in.\n" +
		"6. Paste it below, then click Connect."
	pasteHint      = "Paste the copied request here"
	clipboardNote  = "After Connect, this app empties the clipboard. If you use a clipboard manager, delete the copied text from its history too."
	pasteOnlyHere  = "Paste it only here. Nobody, including support, will ever ask you to send it anywhere."
	connectLabel   = "Connect"
	backLabel      = "Back"
	cancelLabel    = "Cancel"
	tryAgainLabel  = "Try again"
	pasteAgainText = "Paste again"

	connectingTitle = "Connecting to Google…"
	emojiTitle      = "Tap this emoji in Google Messages on your phone"
	pairedText      = "Paired. Connecting…"
	failedTitle     = "Pairing did not complete"

	pasteEmptyText      = "Nothing was pasted. Copy the \"config\" request as cURL, then paste it here."
	pasteTooLargeText   = "That paste is too large. Copy only the \"config\" request as cURL."
	pasteNotObjectText  = "That paste is not a cURL command or a cookie list. Copy the \"config\" request as cURL."
	pasteNoCookieText   = "No cookies were found in that paste. Copy the \"config\" request as cURL, after signing in."
	pasteUnreadableText = "That paste could not be read. Copy the \"config\" request as cURL, then paste it here."

	failWrongEmoji     = "A different emoji was tapped on the phone."
	failTimedOut       = "The emoji was not tapped on the phone in time."
	failCookiesRefused = "Google refused this sign-in: it may have expired or been signed out. " +
		"Sign in again in a private window and paste a new copy."
	failPhoneAway     = "Your phone did not answer. Open Messages on the phone, check that it is online, and try again."
	failNoPhone       = "No phone with Google Messages was found on this Google account."
	failDeclined      = "Pairing was declined on the phone."
	failNetwork       = "Could not reach Google in time. Check your internet connection and try again."
	failUnknown       = "Could not connect. Try again in a moment."
	failBadEmoji      = "The phone sent an emoji this app cannot show, so pairing was stopped."
	attemptsLeftOne   = "1 attempt left with this sign-in."
	attemptsLeftMany  = "%d attempts left with this sign-in."
	attemptsUsedUp    = "Paste a new copy of the request to try again."
	countdownTemplate = "Time left: %d:%02d"
)

// cookiesFoundText is "N of 7 cookies found", plus the missing names only
// (never a value, R-GA-2).
func cookiesFoundText(found, total int, missing []string) string {
	text := fmt.Sprintf("%d of %d cookies found.", found, total)
	if len(missing) > 0 {
		text += " Missing: " + strings.Join(missing, ", ") +
			". Copy the \"config\" request again after signing in."
	}
	return text
}

// attemptsText says how many "Try again" the held sign-in still allows.
func attemptsText(left int) string {
	switch {
	case left <= 0:
		return attemptsUsedUp
	case left == 1:
		return attemptsLeftOne
	default:
		return fmt.Sprintf(attemptsLeftMany, left)
	}
}
