package config

// Google-account (Gaia) pairing: the cookies the user pastes (docs/architecture.md
// §14.1, §14.3; docs/security.md R-GA-2). The paste is a bearer credential for
// the whole Google account, so every limit here applies to bytes we keep as
// little as possible.
const (
	// GaiaRequiredCookieCount is how many of GaiaCookieNames, from the first,
	// pairing needs. The rest are optional.
	GaiaRequiredCookieCount = 6
	// GaiaMaxPasteBytes is the largest paste parsed; a longer one is refused
	// whole. A "Copy as cURL" of the config request is a few KiB.
	GaiaMaxPasteBytes = 64 << 10
	// GaiaMaxCookieValueBytes is the largest cookie value kept; a longer one is
	// dropped (and reported missing by name). Real values are under 200 bytes.
	GaiaMaxCookieValueBytes = 4 << 10
	// GaiaPairAttempts is how many StartGaiaPairing calls one paste allows
	// ("Try again"); after that the cookies are dropped and the user pastes again.
	GaiaPairAttempts = 3
)

// gaiaCookieNames is the allow-list, the mautrix-gmessages connector's list:
// the first GaiaRequiredCookieCount are required, __Secure-1PSIDTS is optional.
// Every other cookie in a paste is dropped without being echoed.
var gaiaCookieNames = [...]string{"SID", "HSID", "SSID", "OSID", "APISID", "SAPISID", "__Secure-1PSIDTS"}

// GaiaCookieNames returns a copy of the cookie allow-list, required names
// first, so no caller can change the list.
func GaiaCookieNames() []string {
	names := gaiaCookieNames
	return names[:]
}
