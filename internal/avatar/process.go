package avatar

import (
	"bytes"
	"image"
	"image/jpeg"
	"sync"

	"golang.org/x/image/draw"

	"messages-native/internal/config"
)

// serial keeps one decode at a time in the process, so the transient peak is
// bounded by one image at the limits. The worst cases are about 20 MB, all
// released after the call: a progressive 4:4:4 JPEG at 1,024² (Go keeps a
// coefficient block per 8×8 block of every component, about 15 MiB) or an
// ADAM7-interlaced 16-bit PNG (one image per pass, about 16 MiB), each plus
// the scaler's 3.75 MiB buffer (§13.3 step 7). Decode takes it too, so call
// it from the Controller's worker, never the UI goroutine.
var serial sync.Mutex

// Process turns the phone's bytes into our thumbnail: a config.AvatarSide
// square JPEG of at most config.AvatarMaxStoredBytes. Any failure is
// ErrNoPhoto (wrapping the reason). The input is never kept or returned.
func Process(in []byte) (out []byte, err error) {
	defer recoverNoPhoto(&out, &err)
	if len(in) == 0 {
		return nil, ErrEmpty
	}
	if len(in) > config.AvatarMaxInputBytes {
		return nil, ErrTooLarge
	}
	f, err := sniff(in)
	if err != nil {
		return nil, err
	}
	serial.Lock()
	defer serial.Unlock()
	src, err := decodeLimited(in, f)
	if err != nil {
		return nil, err
	}
	return encodeThumbnail(scaleSquare(src))
}

// recoverNoPhoto turns a panic anywhere in the pipeline into "no photo", so
// nothing panics out of the package by construction. decodeLimited has its
// own recover; this one also covers scaling and encoding, which today see
// only stdlib image types that already passed withinLimits.
func recoverNoPhoto[T any](out *T, err *error) {
	if recover() != nil {
		var zero T
		*out, *err = zero, ErrDecode
	}
}

// scaleSquare crops the centred square of src and scales it to AvatarSide.
// Transparent pixels land on white: JPEG has no alpha.
func scaleSquare(src image.Image) *image.RGBA {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/2
	crop := image.Rect(x0, y0, x0+side, y0+side)

	dst := image.NewRGBA(image.Rect(0, 0, config.AvatarSide, config.AvatarSide))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	return dst
}

// encodeThumbnail writes pixels only: no EXIF or any other metadata.
func encodeThumbnail(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: config.AvatarJPEGQuality}); err != nil {
		return nil, ErrEncode
	}
	if out.Len() > config.AvatarMaxStoredBytes {
		return nil, ErrOversized
	}
	return out.Bytes(), nil
}
