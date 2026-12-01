// Package emoji holds the pairing emoji as bundled pictures (ADR §14.6,
// docs/security.md R-GA-9).
//
// Fyne's bundled emoji font lacks about a quarter of the emoji libgm can ask
// the user to tap (Unicode 10 and later, and the ZWJ sequences such as the
// lime), and a missing glyph draws a box on the one screen where the user
// must match a picture. So every emoji of libgm's pairing lists is bundled
// here as a 128 px Noto Emoji PNG, the style the phone shows. They come from
// github.com/googlefonts/noto-emoji (commit 99701e07, 2D/png/128; the images
// are under Apache 2.0, noto/LICENSE-APACHE; that repo's own LICENSE, OFL 1.1
// for its fonts, is noto/LICENSE), are committed in the repo and are never
// fetched at run time:
// libgm's SVG helper would build a fonts.gstatic.com URL (R-CO-3), and
// scripts/check-rules.sh forbids it.
package emoji

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/png"
	"strings"
)

// variationSelector16 asks for emoji presentation. Noto names its files
// without it, and the picture is the same with or without it.
const variationSelector16 = '\uFE0F'

//go:embed noto/*.png
var pictures embed.FS

// Picture returns the bundled picture of e, or nil when none is bundled (an
// emoji newer than the bundle). The bytes are our own, from the binary, and
// are decoded with the PNG decoder only: never the global image registry,
// never Fyne (R-IN-5). Nothing is cached: one emoji is shown at a time.
func Picture(e string) image.Image {
	data, err := pictures.ReadFile(fileName(e))
	if err != nil {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

// Has reports whether e has a bundled picture.
func Has(e string) bool {
	_, err := pictures.ReadFile(fileName(e))
	return err == nil
}

// fileName is Noto's file name for e: "emoji_u" and the code points in
// lower-case hex, at least 4 digits, joined by "_", without VS16.
func fileName(e string) string {
	var parts []string
	for _, r := range e {
		if r != variationSelector16 {
			parts = append(parts, fmt.Sprintf("%04x", r))
		}
	}
	return "noto/emoji_u" + strings.Join(parts, "_") + ".png"
}
