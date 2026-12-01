package gaiacookies

import "messages-native/internal/config"

var (
	// allowed is the cookie allow-list, required names first.
	allowed = config.GaiaCookieNames()
	// required is the part of allowed that pairing cannot do without.
	required = allowed[:config.GaiaRequiredCookieCount]
)

// allowedName returns the allow-listed name equal to name, as a constant
// string, so a kept map key never comes from the paste.
func allowedName(name []byte) (string, bool) {
	for _, candidate := range allowed {
		if string(name) == candidate {
			return candidate, true
		}
	}
	return "", false
}

// validValue reports whether value is a non-empty cookie value within
// config.GaiaMaxCookieValueBytes made only of RFC 6265 cookie-octets (printable
// ASCII except space, '"', ',', ';' and '\'). Anything else is dropped: it is
// not a cookie a browser sent, and a control byte could reach a log or a header.
func validValue(value []byte) bool {
	if len(value) == 0 || len(value) > config.GaiaMaxCookieValueBytes {
		return false
	}
	for _, c := range value {
		if c <= ' ' || c >= 0x7f || c == '"' || c == ',' || c == ';' || c == '\\' {
			return false
		}
	}
	return true
}

// missingRequired lists, in allow-list order, the required names not in kept.
// Only names are returned, never values.
func missingRequired(kept map[string]string) []string {
	var missing []string
	for _, name := range required {
		if _, ok := kept[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing
}
