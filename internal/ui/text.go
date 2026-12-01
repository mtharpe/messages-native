package ui

import (
	"fmt"

	"messages-native/internal/config"
)

// User-facing strings. Plain text only; no Google branding. Google is named
// only where the user must act on it (pairing, gaia_text.go).
const (
	appName = "Messages Native"

	statusConnecting      = "Connecting…"
	statusConnected       = "Connected"
	statusReconnecting    = "Reconnecting…"
	statusOffline         = "Offline, showing saved messages"
	statusPhoneOffline    = "Phone not reachable. Check that it is on and online."
	statusActiveElsewhere = "Messages is open in another window"
	statusError           = "Connection error"
	statusUnpaired        = "Not paired"
	statusPairing         = "Pairing…"
	useHereLabel          = "Use here"

	bannerSessionNotSaved   = "Session not saved: no system keyring. You will need to pair again next time."
	bannerSessionSaveFailed = "The session could not be saved. It will not survive a restart."
	bannerCacheMemoryOnly   = "Messages are not saved: no system keyring."
	bannerCacheKeyFailed    = "The local message key could not be removed from the keychain. " +
		"If you are still paired, try Clear local cache again; otherwise remove the entry " +
		"'cache-key' of 'dev.messagesnative.app' in your keychain app (Passwords and Keys, or Keychain Access)."
	bannerSessionDeleteFailed = "The saved session could not be removed from the keychain, so this computer may reconnect at the next launch. " +
		"Choose Log out again, or remove the 'dev.messagesnative.app' entry in your keychain app (Passwords and Keys, or Keychain Access)."
	bannerPreservedCache = "An older encrypted local cache is still on this computer but cannot be read. " +
		"It may contain unsent messages. To remove it, choose Account > Clear local cache."

	tryAgainStatus = "Try again"

	pinLocalText    = "Pin (on this computer only)"
	unpinText       = "Unpin"
	unpinLocalText  = "Unpin (on this computer only)"
	pinnedLocalNote = "Pinned on this computer only"

	conversationMenuTitle = "Conversation"
	pinOpenItem           = "Pin conversation"
	unpinOpenItem         = "Unpin conversation"

	accountMenuTitle    = "Account"
	logoutItem          = "Log out…"
	clearCacheItem      = "Clear local cache…"
	logoutTitle         = "Log out?"
	logoutBody          = "This computer will be unpaired from your phone, and the messages saved on it will be deleted."
	logoutConfirm       = "Log out"
	clearTitle          = "Clear local cache?"
	clearBody           = "The messages saved on this computer will be deleted. You stay paired, and they are downloaded again from your phone."
	clearUnpairedBody   = "The older encrypted local cache on this computer will be deleted. You will need to pair again to download messages from your phone."
	clearConfirm        = "Clear cache"
	pendingOneText      = "1 queued message has not been sent yet. It will be lost and never sent."
	pendingManyText     = " queued messages have not been sent yet. They will be lost and never sent."
	preservedOutboxText = "The older encrypted cache may contain unsent messages that cannot be counted. Clearing it may permanently lose them."

	emptyListText    = "No conversations yet"
	noSelectionText  = "Select a conversation"
	loadingOlderText = "Loading earlier messages…"
	loadingNewerText = "Loading newer messages…"
	composerHint     = "Text message"
	sendLabel        = "Send"
	resendLabel      = "Resend"
	deleteLabel      = "Delete"

	statusTextSending = "Sending…"
	statusTextSent    = "Sent"
	statusTextRead    = "Delivered"
	statusTextQueued  = "Queued, will send when connected"
	statusTextFailed  = "Not sent"
	statusTextUnsure  = "Not confirmed. It may already have been sent, check your phone."

	resendTitle   = "Send again?"
	resendBody    = "This message may already have been sent. Send it again?"
	resendConfirm = "Send again"
)

// pinFullText is the disabled Pin item when the header is full; the limit
// comes from config.MaxPinned so the label cannot drift from the rule.
var pinFullText = fmt.Sprintf("Pin (header full, %d max)", config.MaxPinned)
