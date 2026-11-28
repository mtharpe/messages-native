package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxBodyBytes caps a rendered message body (docs/security.md R-IN-3).
const maxBodyBytes = 64 * 1024

// maxLineRunes caps names and previews: one line never needs more, and a
// hostile 64 KiB "name" would only cost layout time.
const maxLineRunes = 256

// ellipsis marks a cut body.
const ellipsis = "…"

// Unicode separators that break lines like a newline does.
const (
	lineSeparator      = '\u2028'
	paragraphSeparator = '\u2029'
)

// cleanBody prepares untrusted message text for a plain-text widget:
// invisible format characters (bidi controls, zero-width spaces...) and
// control characters are removed, newlines and tabs kept, Unicode line and
// paragraph separators become newlines, and the length is capped. It never
// interprets markup.
func cleanBody(s string) string {
	keep := newTagFilter()
	s = strings.Map(func(r rune) rune {
		switch {
		case !keep(r):
			return -1
		case r == '\n' || r == '\t':
			return r
		case r == lineSeparator || r == paragraphSeparator:
			return '\n'
		case isSpoofingRune(r):
			return -1
		}
		return r
	}, s)
	return capBytes(s, maxBodyBytes)
}

// cleanLine prepares an untrusted name or preview for a single line: like
// cleanBody, but every line break becomes a space and the length is capped
// at maxLineRunes.
func cleanLine(s string) string {
	keep := newTagFilter()
	s = strings.Map(func(r rune) rune {
		switch {
		case !keep(r):
			return -1
		case r == '\n' || r == '\r' || r == '\t' || r == lineSeparator || r == paragraphSeparator:
			return ' '
		case isSpoofingRune(r):
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) <= maxLineRunes {
		return s
	}
	return string([]rune(s)[:maxLineRunes]) + ellipsis
}

// capBytes cuts s at max bytes on a rune boundary and marks the cut.
func capBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

// Characters kept although they are format (Cf) characters: ZWNJ and ZWJ
// shape Persian/Indic text and join emoji sequences. Tag characters are kept
// only inside a subdivision flag (black flag, tags, cancel tag); anywhere
// else they are invisible text and are dropped by newTagFilter.
const (
	zeroWidthNonJoiner = '\u200C'
	zeroWidthJoiner    = '\u200D'
	tagFirst           = '\U000E0020'
	tagLast            = '\U000E007F'
	blackFlag          = '\U0001F3F4'
)

// newTagFilter returns a stateful check, for one pass over a string, that
// accepts a tag character only after a black flag and until the cancel tag.
func newTagFilter() func(r rune) bool {
	inFlag := false
	return func(r rune) bool {
		if r < tagFirst || r > tagLast {
			inFlag = r == blackFlag
			return true
		}
		if !inFlag {
			return false
		}
		if r == tagLast {
			inFlag = false
		}
		return true
	}
}

// isSpoofingRune reports control characters and invisible format characters
// (bidi embeddings/overrides/isolates and marks, zero-width space, word
// joiner, BOM, soft hyphen, interlinear annotations...) that can disguise
// text or make two names look identical.
func isSpoofingRune(r rune) bool {
	if unicode.IsControl(r) {
		return true
	}
	if r == zeroWidthNonJoiner || r == zeroWidthJoiner || (r >= tagFirst && r <= tagLast) {
		return false
	}
	return unicode.Is(unicode.Cf, r)
}
