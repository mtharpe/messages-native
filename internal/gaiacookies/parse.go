package gaiacookies

import (
	"bytes"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// utf8BOM is dropped from the start of a paste (some editors add it).
var utf8BOM = []byte("\xef\xbb\xbf")

// Parse extracts the allow-listed cookies from a pasted "Copy as cURL" command
// (Firefox -H 'Cookie: …', Chrome -b '…', bash '…' or $'…' quoting, Windows "…"
// or cmd ^"…^" quoting) or from a JSON object of strings.
//
// It returns the kept cookies, and the names of the required cookies that are
// missing (absent, empty, too long or malformed): names only, never values. A
// paste with no required cookie at all is not an error; missing then lists
// all of them. Parse never modifies or keeps paste: the caller zeroes it with
// clear(paste) right after. On error the cookies are empty.
func Parse(paste []byte) (domain.GoogleCookies, []string, error) {
	if len(paste) > config.GaiaMaxPasteBytes {
		return domain.GoogleCookies{}, nil, ErrTooLarge
	}
	text := bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(paste), utf8BOM))
	if len(text) == 0 {
		return domain.GoogleCookies{}, nil, ErrEmpty
	}
	kept := make(map[string]string, len(allowed))
	var err error
	if text[0] == '{' || text[0] == '[' {
		err = keepFromJSON(kept, text)
	} else {
		err = keepFromCurl(kept, text)
	}
	if err != nil {
		clear(kept)
		return domain.GoogleCookies{}, nil, err
	}
	missing := missingRequired(kept)
	return domain.NewGoogleCookies(kept), missing, nil
}
