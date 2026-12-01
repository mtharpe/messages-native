package ui

import (
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"

	"messages-native/internal/ui/emoji"
)

const (
	// pairingEmojiSize is the drawn size of the emoji to tap (ADR §14.6).
	pairingEmojiSize = 96
	// maxPairingEmojiRunes bounds what libgm may send: its longest emoji is a
	// three-rune ZWJ sequence; anything far longer is not an emoji (R-GA-9).
	maxPairingEmojiRunes = 8
	variationSelector16  = '\uFE0F'
	combiningKeycap      = '\u20E3'
)

// validPairingEmoji reports whether e is short and made only of emoji code
// points (symbols, modifiers, ZWJ, VS16, keycap), so nothing else reaches
// the screen (R-GA-9).
func validPairingEmoji(e string) bool {
	if e == "" || !utf8.ValidString(e) || utf8.RuneCountInString(e) > maxPairingEmojiRunes {
		return false
	}
	for _, r := range e {
		switch {
		case unicode.Is(unicode.So, r), unicode.Is(unicode.Sk, r):
		case r == zeroWidthJoiner, r == variationSelector16, r == combiningKeycap:
		default:
			return false
		}
	}
	return true
}

// emojiPicture draws the pairing emoji locally: the bundled Noto picture
// when there is one, else the text with the app's fonts (an emoji newer than
// the bundle). It never fetches anything (R-GA-9, R-CO-3).
type emojiPicture struct {
	root  *fyne.Container
	image *canvas.Image
	text  *canvas.Text
	shown string
}

func newEmojiPicture() *emojiPicture {
	p := &emojiPicture{}
	p.image = canvas.NewImageFromImage(nil)
	p.image.FillMode = canvas.ImageFillContain
	p.image.ScaleMode = canvas.ImageScaleSmooth
	p.image.SetMinSize(fyne.NewSquareSize(pairingEmojiSize))
	p.text = canvas.NewText("", nil)
	p.text.TextSize = pairingEmojiSize
	p.text.Alignment = fyne.TextAlignCenter
	p.root = container.NewCenter(container.NewStack(p.image, p.text))
	p.clear()
	return p
}

func (p *emojiPicture) object() fyne.CanvasObject { return p.root }

// set shows e, which validPairingEmoji has accepted.
func (p *emojiPicture) set(e string) {
	p.shown = e
	if img := emoji.Picture(e); img != nil {
		p.image.Image = img
		p.image.Show()
		p.text.Text = ""
		p.text.Hide()
	} else {
		p.image.Image = nil
		p.image.Hide()
		p.text.Text = e
		p.text.Color = fynetheme.Color(fynetheme.ColorNameForeground)
		p.text.Show()
	}
	p.image.Refresh()
	p.text.Refresh()
}

// clear drops the emoji (success, cancel, failure, close: R-GA-9).
func (p *emojiPicture) clear() {
	p.shown = ""
	p.image.Image = nil
	p.image.Hide()
	p.text.Text = ""
	p.text.Hide()
	p.image.Refresh()
	p.text.Refresh()
}
