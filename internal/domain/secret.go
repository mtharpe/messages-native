package domain

import "fmt"

const redacted = "[redacted]"

// Secret holds key material (the pairing QR URL). Every formatting path prints
// "[redacted]", so an accidental %v, log field or panic never leaks it
// (docs/security.md R-LG-5, R-QR-1). Only Reveal returns the value, and only
// the QR widget should call it.
type Secret struct {
	value string
}

// NewSecret wraps a sensitive value.
func NewSecret(value string) Secret { return Secret{value: value} }

// Reveal returns the raw value. Never log, copy or persist it.
func (s Secret) Reveal() string { return s.value }

// IsEmpty reports whether no value is held.
func (s Secret) IsEmpty() bool { return s.value == "" }

func (s Secret) String() string   { return redacted }
func (s Secret) GoString() string { return redacted }

// Format makes every verb (%v, %+v, %#v, %s, %q, %x...) print the placeholder.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// MarshalText keeps the value out of JSON and text encoders.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
