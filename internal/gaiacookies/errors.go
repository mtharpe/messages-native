package gaiacookies

import "errors"

// Parse errors. They are constants on purpose: a wrapped json or regexp error
// could quote the paste, which holds account credentials (R-GA-2).
var (
	// ErrEmpty: nothing but white space was pasted.
	ErrEmpty = errors.New("nothing was pasted")
	// ErrTooLarge: the paste is over config.GaiaMaxPasteBytes; it is refused whole.
	ErrTooLarge = errors.New("the pasted text is too long")
	// ErrNotJSONObject: the paste starts like JSON but is not one JSON object
	// whose values are all strings.
	ErrNotJSONObject = errors.New("the pasted text looks like JSON but is not a JSON object of strings")
	// ErrNoCookieHeader: no cookie argument (-H 'Cookie: …' or -b '…') was found.
	ErrNoCookieHeader = errors.New("no cookie header found in the pasted text")
)
