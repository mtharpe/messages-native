package avatar

import "errors"

// ErrNoPhoto is what every rejection is: the UI shows initials. The reasons
// below wrap it, for counting only.
var ErrNoPhoto = errors.New("avatar: no photo")

// Rejection reasons. errors.Is(err, ErrNoPhoto) holds for each of them.
var (
	ErrEmpty     = reason("empty input")
	ErrTooLarge  = reason("input too large")
	ErrFormat    = reason("format not allowed")
	ErrBounds    = reason("dimensions out of limits")
	ErrDecode    = reason("decode failed")
	ErrEncode    = reason("re-encode failed")
	ErrOversized = reason("thumbnail too large to keep")
)

type reasonError struct{ msg string }

func reason(msg string) error { return &reasonError{msg: msg} }

func (e *reasonError) Error() string { return "avatar: no photo: " + e.msg }

func (e *reasonError) Unwrap() error { return ErrNoPhoto }
