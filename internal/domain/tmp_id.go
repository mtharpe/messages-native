package domain

import "github.com/google/uuid"

// NewTmpID returns a random temporary message ID in the format the phone
// expects: a random (v4) UUID, as libgm's util.GenerateTmpID ("matches what
// the native app does"). The caller stores it (in the outbox) before calling
// SendText, so a send cut short by a crash can be matched against fetched
// messages (docs/architecture.md §11.5).
func NewTmpID() string { return uuid.NewString() }

// ValidTmpID reports whether s is a canonical lowercase random UUID, the
// format NewTmpID produces.
func ValidTmpID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.Version() == 4 && id.Variant() == uuid.RFC4122 && id.String() == s
}
