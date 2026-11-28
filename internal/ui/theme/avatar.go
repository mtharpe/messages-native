package theme

import (
	"hash/fnv"
	"image/color"
	"strings"
	"unicode"
)

// avatarColors are the fills an avatar can get; they keep white initials
// readable in both variants.
var avatarColors = []color.NRGBA{
	rgb(0x1a, 0x73, 0xe8), rgb(0xd9, 0x30, 0x25), rgb(0x18, 0x80, 0x38),
	rgb(0xe3, 0x74, 0x00), rgb(0x93, 0x34, 0xe6), rgb(0x00, 0x7b, 0x83),
	rgb(0xc5, 0x22, 0x1f), rgb(0x5e, 0x35, 0xb1), rgb(0x00, 0x89, 0x7b),
	rgb(0x6d, 0x4c, 0x41), rgb(0xc2, 0x18, 0x5b), rgb(0x3f, 0x51, 0xb5),
}

// maxInitials is how many letters an avatar shows.
const maxInitials = 2

// fallbackInitial is shown when a name has no letter or digit.
const fallbackInitial = "#"

// AvatarColor picks a fill from a hash of the conversation ID, so a
// conversation keeps its colour across launches. Nothing is fetched.
func AvatarColor(convID string) color.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(convID))
	return avatarColors[h.Sum32()%uint32(len(avatarColors))]
}

// Initials returns up to two uppercase initials of name ("Alex Example" ->
// "AE"), or "#" for a name made only of digits and symbols (a phone number).
func Initials(name string) string {
	var out []rune
	for _, word := range strings.Fields(name) {
		r := firstLetter(word)
		if r == 0 {
			continue
		}
		out = append(out, unicode.ToUpper(r))
		if len(out) == maxInitials {
			break
		}
	}
	if len(out) == 0 {
		return fallbackInitial
	}
	return string(out)
}

func firstLetter(word string) rune {
	for _, r := range word {
		if unicode.IsLetter(r) {
			return r
		}
	}
	return 0
}
