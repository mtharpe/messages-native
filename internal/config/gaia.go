package config

import "time"

// Google-account (Gaia) pairing and session timing (docs/architecture.md
// §14.2, §14.4; docs/security.md R-GA-6). The cookie limits are in
// gaia_cookies.go, the host allow-list in google_hosts.go.
const (
	// GaiaConfigTimeout bounds FetchConfig, the first request of a pairing.
	GaiaConfigTimeout = 30 * time.Second
	// GaiaConfirmTimeout is how long the phone has for the emoji tap.
	GaiaConfirmTimeout = 3 * time.Minute
	// CookieCheckInterval is how often gmclient compares the Google cookie
	// jar's digest while connected; a crash loses at most this much rotation.
	CookieCheckInterval = time.Minute
)
