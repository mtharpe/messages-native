package domain

import "fmt"

// GoogleCookies is the allow-listed cookie set from the user's paste, for
// Google-account pairing (docs/architecture.md §14). The cookies are a
// session of the whole Google account (R-GA-1): every formatting path prints
// "[redacted]" (R-LG-5), and only gmclient calls Reveal.
type GoogleCookies struct {
	values map[string]string
}

// NewGoogleCookies takes ownership of m: the caller must not keep or change it.
func NewGoogleCookies(m map[string]string) GoogleCookies { return GoogleCookies{values: m} }

// Reveal returns the cookies by name. Never log, copy into a string, or persist
// them; gmclient copies the map into libgm's AuthData and drops its reference.
func (c GoogleCookies) Reveal() map[string]string { return c.values }

// Len is the number of cookies held. Names and counts are not secret.
func (c GoogleCookies) Len() int { return len(c.values) }

// Clear empties the map in place and drops it. Go strings cannot be zeroed;
// this drops every reference this value holds (T8).
func (c *GoogleCookies) Clear() {
	clear(c.values)
	c.values = nil
}

func (GoogleCookies) String() string   { return redacted }
func (GoogleCookies) GoString() string { return redacted }

// Format makes every verb print the placeholder.
func (GoogleCookies) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// MarshalText keeps the values out of JSON and text encoders.
func (GoogleCookies) MarshalText() ([]byte, error) { return []byte(redacted), nil }
