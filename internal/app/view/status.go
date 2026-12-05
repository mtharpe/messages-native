package view

import "messages-native/internal/domain"

// Status is what the window and the status bar show.
type Status struct {
	State domain.ConnState
	// Paired is true when a session exists (restored from the keychain or
	// just paired). The window shows the pairing screen iff !Paired, and
	// composing is allowed only while paired. The Controller's Start() sets
	// it before the UI's first read.
	Paired bool
	// PreservedCache means an older encrypted cache file is retained but
	// unreadable with this machine's current key. PendingOutbox does not
	// include that file: it may contain unsent messages of unknown count.
	// The UI must warn before an explicit purge, even when PendingOutbox is 0.
	PreservedCache bool
	// Cause classifies a degraded state; CauseNetwork means offline, and the
	// bar reads "Offline, showing saved messages".
	Cause   domain.ConnCause
	Banners []Banner
}

// HasBanner reports whether b is among the active banners.
func (s Status) HasBanner(b Banner) bool {
	for _, active := range s.Banners {
		if active == b {
			return true
		}
	}
	return false
}

// Banner is a persistent warning shown above the content.
type Banner int

const (
	// BannerSessionNotSaved: no system keyring, the session lives for this run
	// only (docs/security.md R-KC-2).
	BannerSessionNotSaved Banner = iota
	// BannerSessionSaveFailed: re-saving the session after a refresh failed
	// (R-KC-4).
	BannerSessionSaveFailed
	// BannerCacheMemoryOnly: no keyring, or the cache could not open or be
	// reopened; messages are not saved on disk (R-CA-5, ADR §11.6, #37).
	BannerCacheMemoryOnly
	// BannerUnpairFailed: logout wiped this computer but could not reach the
	// phone; the user must remove the device on the phone (R-KC-5).
	BannerUnpairFailed
	// BannerCacheKeyDeleteFailed: shredding the cache key in the keychain
	// failed during logout or "Clear local cache"; the user is told to retry
	// or remove the entry by hand (R-CA-7).
	BannerCacheKeyDeleteFailed
	// BannerSessionDeleteFailed: logout (or dropping a corrupt session) could
	// not remove the saved session from the keychain, even after a retry. The
	// session may come back at the next launch: the user is told to log out
	// again or remove "dev.messagesnative.app" in their keychain app (R-KC-5).
	BannerSessionDeleteFailed
	// BannerLoggedOut: the user logged out. The Google cookies they pasted are
	// not revoked by that: the banner says how to sign that browser session
	// out (view.GaiaLoggedOutText, R-GA-8, F14). Cleared by the next pairing.
	BannerLoggedOut
	// BannerForeignSession: the keychain holds a session of another computer
	// (a synced password database, a migrated keychain, a restored backup).
	// It is not used and not deleted; the user pairs this computer
	// (view.ForeignSessionText, R-MM-2, F16). Cleared by the next pairing.
	BannerForeignSession

	// BannerCount is the number of banners. Keep it LAST: add new banners
	// above it, so the UI test that every banner has text covers them.
	BannerCount
)
