package avatar

import (
	"image"

	"messages-native/internal/config"
)

// Decode reads back a thumbnail made by Process, for the UI. The cache is
// authenticated, but the limits stay (R-IN-5, MUST): JPEG only, at most
// config.AvatarMaxStoredBytes, the same header and bounds checks, under
// recover, and exactly AvatarSide square, since Process makes nothing else.
func Decode(ours []byte) (img image.Image, err error) {
	defer recoverNoPhoto(&img, &err)
	if len(ours) == 0 {
		return nil, ErrEmpty
	}
	if len(ours) > config.AvatarMaxStoredBytes {
		return nil, ErrTooLarge
	}
	if f, err := sniff(ours); err != nil || f != formatJPEG {
		return nil, ErrFormat
	}
	serial.Lock()
	defer serial.Unlock()
	img, err = decodeLimited(ours, formatJPEG)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() != config.AvatarSide || b.Dy() != config.AvatarSide {
		return nil, ErrBounds
	}
	return img, nil
}
