package port

import "messages-native/internal/domain"

// Status is what the window and the status bar show.
type Status struct {
	State domain.ConnState
	// Paired is true when a session exists (restored from the keychain or
	// just paired). Composing is allowed only while paired.
	Paired bool
	// Offline is true when the network is unreachable: with StateConnecting
	// or StateReconnecting the bar reads "Offline, showing saved messages".
	Offline bool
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
	// BannerCacheMemoryOnly: no keyring or the cache could not open, messages
	// are not saved on disk (R-CA-5, ADR §11.6).
	BannerCacheMemoryOnly
)
