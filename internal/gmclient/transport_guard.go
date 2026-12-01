package gmclient

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"go.mau.fi/util/exhttp"

	"messages-native/internal/config"
)

// This is the only file that sets libgm's proxy hook or transport (R-GA-5,
// enforced by scripts/check-rules.sh).

// errBlockedHost: a request to a host outside config.GoogleMessagesHosts, or
// not over HTTPS, was refused before it left this computer. It carries no URL.
var errBlockedHost = errors.New("request outside the google messages host allow-list blocked")

// guardedProxy is the transport's Proxy hook, so it runs for every request
// libgm makes, redirects included. It refuses anything but HTTPS to an
// allow-listed host (the Google account cookies must never reach another
// host, T15), then applies the system proxy policy (R-GA-5: respect system
// policies; through an HTTPS proxy, TLS stays end to end with Google).
func guardedProxy(req *http.Request) (*url.URL, error) {
	if req.URL == nil || req.URL.Scheme != "https" || !slices.Contains(config.GoogleMessagesHosts(), req.URL.Hostname()) {
		return nil, errBlockedHost
	}
	return http.ProxyFromEnvironment(req)
}

// httpSettings: libgm's sensible timeouts, system CA roots, TLS 1.2 or newer,
// certificate checks on (R-TR-1), and the host guard.
func httpSettings() exhttp.ClientSettings {
	settings := exhttp.SensibleClientSettings
	settings.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	settings.InsecureTLS = false
	settings.HTTPProxy = guardedProxy
	return settings
}
