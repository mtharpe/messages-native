package ui

import (
	"image"

	"github.com/skip2/go-qrcode"

	"messages-native/internal/domain"
)

// qrPixels is the side of the generated QR bitmap; qrDisplaySize is its size
// on screen (device-independent pixels).
const (
	qrPixels      = 512
	qrDisplaySize = 280
)

// renderQR turns the pairing secret into a bitmap. The secret is revealed
// only here, handed to the encoder and not kept (docs/security.md R-QR-1).
// The error never carries the value.
func renderQR(secret domain.Secret) (image.Image, error) {
	code, err := qrcode.New(secret.Reveal(), qrcode.Medium)
	if err != nil {
		return nil, errQREncode
	}
	code.DisableBorder = false
	img := code.Image(qrPixels)
	code.Content = "" // drop the encoder's copy of the URL
	return img, nil
}

type uiError string

func (e uiError) Error() string { return string(e) }

// errQREncode replaces the encoder's error, which might quote the input.
const errQREncode = uiError("could not draw the pairing code")
