package gaiacookies

import (
	"bytes"
	"regexp"
	"slices"
)

// cookieArg is one way "Copy as cURL" writes the cookies: Firefox writes
// -H 'Cookie: a=b; c=d', Chrome writes -b 'a=b; c=d'. Bash quoting is '…', or
// $'…' where \ escapes the next byte; Windows uses "…", or ^"…^" for cmd, where
// ^ escapes the next byte. Go regexp has no back-references, hence one pattern
// per quote style. The flag is case-sensitive (-h is curl's help); the header
// name "cookie" is not.
type cookieArg struct {
	pattern *regexp.Regexp
	escape  byte // 0: none; otherwise the byte that escapes the next one
}

var cookieArgs = []cookieArg{
	{pattern: regexp.MustCompile(`(?s)(?:-H|--header)\s+'\s*(?i:cookie):\s*([^']*)'`)},
	{pattern: regexp.MustCompile(`(?s)(?:-H|--header)\s+\$'\s*(?i:cookie):\s*((?:[^'\\]|\\.)*)'`), escape: '\\'},
	{pattern: regexp.MustCompile(`(?s)(?:-H|--header)\s+"\s*(?i:cookie):\s*([^"]*)"`)},
	{pattern: regexp.MustCompile(`(?s)(?:-H|--header)\s+\^"\s*(?i:cookie):\s*((?:[^^"]|\^[^"])*)\^"`), escape: '^'},
	{pattern: regexp.MustCompile(`(?s)(?:\s-b|--cookie)\s+'([^']*)'`)},
	{pattern: regexp.MustCompile(`(?s)(?:\s-b|--cookie)\s+\$'((?:[^'\\]|\\.)*)'`), escape: '\\'},
	{pattern: regexp.MustCompile(`(?s)(?:\s-b|--cookie)\s+"([^"]*)"`)},
	{pattern: regexp.MustCompile(`(?s)(?:\s-b|--cookie)\s+\^"((?:[^^"]|\^[^"])*)\^"`), escape: '^'},
}

// cookieMatch is one cookie argument found in the paste.
type cookieMatch struct {
	start  int    // offset of the argument in the paste
	header []byte // the "a=b; c=d" part, a slice of the paste
	escape byte
}

// keepFromCurl finds every cookie argument in a copied curl command and keeps
// the allow-listed cookies, reading the arguments in the order they appear.
// The matches are slices of text, not copies; an unescaped header is a copy,
// zeroed after use.
func keepFromCurl(kept map[string]string, text []byte) error {
	var matches []cookieMatch
	for _, arg := range cookieArgs {
		for _, loc := range arg.pattern.FindAllSubmatchIndex(text, -1) {
			matches = append(matches, cookieMatch{start: loc[0], header: text[loc[2]:loc[3]], escape: arg.escape})
		}
	}
	if len(matches) == 0 {
		return ErrNoCookieHeader
	}
	slices.SortStableFunc(matches, func(a, b cookieMatch) int { return a.start - b.start })
	for _, match := range matches {
		if match.escape == 0 {
			keepFromHeader(kept, match.header)
			continue
		}
		header := unescape(match.header, match.escape)
		keepFromHeader(kept, header)
		clear(header)
	}
	return nil
}

// keepFromHeader splits "a=b; c=d" and keeps the allow-listed names with a
// valid value. The first occurrence of a name wins, as in a browser's Cookie
// header.
func keepFromHeader(kept map[string]string, header []byte) {
	for _, pair := range bytes.Split(header, []byte(";")) {
		rawName, value, ok := bytes.Cut(bytes.TrimSpace(pair), []byte("="))
		if !ok {
			continue
		}
		name, wanted := allowedName(rawName)
		if !wanted || !validValue(value) {
			continue
		}
		if _, seen := kept[name]; !seen {
			kept[name] = string(value)
		}
	}
}

// unescape returns a copy of s with each escape sequence <escape>x replaced
// by x. A cookie value never needs an escape, so this only matters for other
// cookies in the same header (a quote inside one must not end the argument).
func unescape(s []byte, escape byte) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == escape && i+1 < len(s) {
			i++
		}
		out = append(out, s[i])
	}
	return out
}
