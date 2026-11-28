package domain

import "fmt"

// SessionData is the serialized session (libgm AuthData: keys and tokens).
// Like Secret, every formatting path prints "[redacted]" (R-LG-5). It is
// passed to and from session.SecretStore as is, with no conversion; convert
// to []byte only where a library needs raw bytes (the keyring, libgm).
type SessionData []byte

func (SessionData) String() string   { return redacted }
func (SessionData) GoString() string { return redacted }

// Format makes every verb print the placeholder.
func (SessionData) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// MarshalText keeps the bytes out of JSON and text encoders.
func (SessionData) MarshalText() ([]byte, error) { return []byte(redacted), nil }
