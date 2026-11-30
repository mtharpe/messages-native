package avatar

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"io"

	"messages-native/internal/config"
)

// format is one of the two allowed encodings.
type format int

const (
	formatJPEG format = iota + 1
	formatPNG
)

var (
	magicJPEG = []byte{0xFF, 0xD8, 0xFF}
	magicPNG  = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
)

// sniff reads the magic bytes only: a file name or a MIME type is never trusted.
func sniff(b []byte) (format, error) {
	switch {
	case bytes.HasPrefix(b, magicJPEG):
		return formatJPEG, nil
	case bytes.HasPrefix(b, magicPNG):
		return formatPNG, nil
	default:
		return 0, ErrFormat
	}
}

// decoder is the direct pair for one format, never the global registry.
type decoder struct {
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

// decoders is a variable so a test can make decoding panic.
var decoders = map[format]decoder{
	formatJPEG: {config: jpeg.DecodeConfig, decode: jpeg.Decode},
	formatPNG:  {config: png.DecodeConfig, decode: png.Decode},
}

// withinLimits is the one dimension check, run on the header and again on
// the decoded image.
func withinLimits(width, height int) bool {
	return width > 0 && height > 0 &&
		width <= config.AvatarMaxSide && height <= config.AvatarMaxSide &&
		width*height <= config.AvatarMaxPixels
}

// decodeLimited decodes b as f. The header is checked before any pixel
// buffer is allocated, both reads use a fresh reader over the same slice
// (never a stream read twice), and the decoded bounds are checked again
// (R-IN-5, MUST). A panic in a decoder is "no photo".
func decodeLimited(b []byte, f format) (img image.Image, err error) {
	defer func() {
		if recover() != nil {
			img, err = nil, ErrDecode
		}
	}()
	d := decoders[f]
	cfg, err := d.config(bytes.NewReader(b))
	if err != nil {
		return nil, ErrDecode
	}
	if !withinLimits(cfg.Width, cfg.Height) {
		return nil, ErrBounds
	}
	img, err = d.decode(bytes.NewReader(b))
	if err != nil {
		return nil, ErrDecode
	}
	if bounds := img.Bounds(); !withinLimits(bounds.Dx(), bounds.Dy()) {
		return nil, ErrBounds
	}
	return img, nil
}
