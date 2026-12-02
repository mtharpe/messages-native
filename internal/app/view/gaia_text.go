package view

// Texts the security rules require word for word in substance (docs/security.md
// R-GA-4, R-GA-8, F14), kept here, once, so the UI renders them and a review
// reads them in one place. The UI may lay them out, not weaken them.

// ConsentVersion numbers the consent text. Bump it when the text changes in
// substance. No consent is stored (R-CO-2): the consent screen is shown every
// time the app is unpaired, so the current version is always the one asked.
// Version 2 is Google-account pairing with pasted cookies (ADR §14).
const ConsentVersion = 2

// GaiaConsentText is the consent screen (R-GA-4, R-CO-1). The paste field is
// enabled only after the user accepts it.
const GaiaConsentText = "Messages Native works with the Messages app on your Android phone. " +
	"Your phone keeps sending and receiving your texts; this computer is a paired screen for it.\n\n" +
	"To pair, you sign in to your Google account in a browser and paste its cookies here. " +
	"These cookies give full access to your whole Google account (Gmail, Drive, Photos), not only Messages. " +
	"They stay on this computer, in the system keychain, and are sent only to Google's Messages servers.\n\n" +
	"Logging out of this app does not revoke them. Only signing out that browser session does: " +
	"Google Account › Security › Your devices. Use a private browser window, " +
	"and close it without signing out.\n\n" +
	"Never paste these cookies anywhere else or send them to anyone: " +
	"Messages Native will never ask you to, and no real support person will.\n\n" +
	"Your messages travel through Google's servers to your phone. " +
	"Their content is encrypted, but Google can see metadata: who you are messaging, and when.\n\n" +
	"Nothing is sent to the network until you click Connect."

// GaiaLoggedOutText is shown after a logout (BannerLoggedOut, R-GA-8, F14).
const GaiaLoggedOutText = "This computer no longer holds your Messages session. " +
	"The Google cookies you pasted stay valid until you sign out that browser session: " +
	"Google Account › Security › Your devices."

// GaiaUnpairFailedText is added when the logout could not reach the phone
// (BannerUnpairFailed, R-GA-8).
const GaiaUnpairFailedText = "This computer could not tell your phone. " +
	"Remove it on the phone: Messages › Device pairing."

// GaiaSessionEndedText is shown after Google ended the session (Status Cause
// CauseAuth with Paired false, R-GA-7). It makes no universal erase claim:
// an older encrypted cache may be intentionally retained.
const GaiaSessionEndedText = "Your Google session ended, so this computer was signed out. " +
	"Sign in again in a private browser window and paste new cookies to reconnect."

// GaiaSessionEndedRetainedCacheText explains the preserved legacy file and
// points to the only explicit local purge when Status.PreservedCache is true.
const GaiaSessionEndedRetainedCacheText = "Your Google session ended, so this computer was signed out. " +
	"An older encrypted local cache remains on this computer and may contain unsent messages. " +
	"To remove it, choose Account > Clear local cache. " +
	"Sign in again in a private browser window and paste new cookies to reconnect."
