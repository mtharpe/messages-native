package avatar

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"testing"

	"messages-native/internal/config"
)

const (
	kib = 1 << 10
	mib = 1 << 20
	// bombAllocCeiling: rejecting a bomb allocates no pixel buffer.
	bombAllocCeiling = 64 * kib
	// sixteenBitPixelBytes: RGBA64 is 8 bytes per pixel.
	sixteenBitPixelBytes = 8
	// scalerCellBytes: x/image/draw's kernel scaler keeps one [4]float64
	// per (destination column, source row), so AvatarSide × source height.
	scalerCellBytes = 32
	// sixteenBitSlack covers the PNG reader, its row buffers and our
	// thumbnail on top of the canvas and the scaler's buffer.
	sixteenBitSlack = 1 * mib
)

func requireNoPhoto(t *testing.T, err error, want error) {
	t.Helper()
	if !errors.Is(err, ErrNoPhoto) {
		t.Fatalf("err = %v, want a no-photo rejection", err)
	}
	if want != nil && !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

// requireThumbnail checks the output contract of Process.
func requireThumbnail(t *testing.T, out []byte) image.Image {
	t.Helper()
	if len(out) == 0 || len(out) > config.AvatarMaxStoredBytes {
		t.Fatalf("thumbnail is %d bytes, want 1..%d", len(out), config.AvatarMaxStoredBytes)
	}
	img, err := Decode(out)
	if err != nil {
		t.Fatalf("Decode(own thumbnail) = %v", err)
	}
	if b := img.Bounds(); b.Dx() != config.AvatarSide || b.Dy() != config.AvatarSide {
		t.Fatalf("thumbnail is %v, want %d px square", b, config.AvatarSide)
	}
	return img
}

func TestProcessAcceptsSmallJPEGAndPNG(t *testing.T) {
	for name, in := range map[string][]byte{
		"96x96 JPEG":  encodeJPEG(t, gradient(96, 96)),
		"512x512 PNG": encodePNG(t, gradient(512, 512)),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := Process(in)
			if err != nil {
				t.Fatalf("Process = %v", err)
			}
			requireThumbnail(t, out)
		})
	}
}

func TestProcessRejectsHostileInputs(t *testing.T) {
	small := encodeJPEG(t, gradient(64, 64))
	noisy := encodeJPEG(t, noise(200, 200))
	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 32)...)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`)
	heif := append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 16)...)
	oversized := append(bytes.Clone(small), make([]byte, 600*kib-len(small))...) // valid JPEG, trailing bytes

	cases := []struct {
		name string
		in   []byte
		want error
	}{
		{"zero-length", nil, ErrEmpty},
		{"600 KiB of valid JPEG", oversized, ErrTooLarge},
		{"GIF claiming .jpg", encodeGIF(t, gradient(16, 16)), ErrFormat},
		{"WebP claiming .jpg", webp, ErrFormat},
		{"SVG claiming .jpg", svg, ErrFormat},
		{"HEIF claiming .jpg", heif, ErrFormat},
		{"truncated JPEG", noisy[:len(noisy)/2], ErrDecode},
		{"2000x1500 JPEG", encodeJPEG(t, image.NewGray(image.Rect(0, 0, 2000, 1500))), ErrBounds},
		{"PNG bomb 60000x60000", bombPNG(60000, 60000), ErrBounds},
		{"PNG 1025 wide", bombPNG(config.AvatarMaxSide+1, 1), ErrBounds},
		{"PNG zero height", bombPNG(1, 0), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := Process(c.in)
			if out != nil {
				t.Fatalf("Process returned %d bytes for a rejected input", len(out))
			}
			requireNoPhoto(t, err, c.want)
		})
	}
}

func TestBombRejectedWithoutLargeAllocation(t *testing.T) {
	bomb := bombPNG(60000, 60000)
	var err error
	got := allocated(func() { _, err = Process(bomb) })
	requireNoPhoto(t, err, ErrBounds)
	if got > bombAllocCeiling {
		t.Fatalf("rejecting the bomb allocated %d bytes, want ≤ %d", got, bombAllocCeiling)
	}
}

// A second, larger SOF after a small first one would fool a header check
// that stops at the first. Go's JPEG reader refuses multiple SOF markers
// already in DecodeConfig, so the frame never reaches a decoder: this pins
// that behaviour (if it changes, the re-check of decoded bounds still holds).
func TestDoubleSOFJPEGRejected(t *testing.T) {
	in := doubleSOF(t, encodeJPEG(t, gradient(16, 16)), 2000, 2000)

	if _, err := jpeg.DecodeConfig(bytes.NewReader(in)); err == nil {
		t.Fatal("jpeg.DecodeConfig accepted two SOF markers: Go's behaviour changed, re-check R-IN-5")
	}
	if _, err := jpeg.Decode(bytes.NewReader(in)); err == nil {
		t.Fatal("jpeg.Decode accepted two SOF markers: Go's behaviour changed, re-check R-IN-5")
	}
	_, err := Process(in)
	requireNoPhoto(t, err, ErrDecode)
}

// A 16-bit 1,024² PNG is the largest input allowed: accepted, and the
// transient allocation is pinned (§13.3 step 7): the 8 MiB RGBA64 canvas plus
// the scaler's 3.75 MiB buffer, about 12 MB, all released after the call.
func TestSixteenBitPNGAcceptedWithPinnedPeak(t *testing.T) {
	in := encodePNG(t, gradient16(config.AvatarMaxSide, config.AvatarMaxSide))
	if len(in) > config.AvatarMaxInputBytes {
		t.Fatalf("fixture is %d bytes, over the input cap: make it compress better", len(in))
	}
	canvas := uint64(config.AvatarMaxPixels * sixteenBitPixelBytes)
	scaler := uint64(config.AvatarSide * config.AvatarMaxSide * scalerCellBytes)
	var out []byte
	var err error
	got := allocated(func() { out, err = Process(in) })
	if err != nil {
		t.Fatalf("Process = %v", err)
	}
	requireThumbnail(t, out)
	if got < canvas+scaler || got > canvas+scaler+sixteenBitSlack {
		t.Fatalf("allocated %d bytes, want %d..%d (canvas + scaler)", got, canvas+scaler, canvas+scaler+sixteenBitSlack)
	}
}

func TestProcessStripsEXIF(t *testing.T) {
	in := withEXIF(encodeJPEG(t, gradient(200, 200)))
	if !bytes.Contains(in, []byte(exifCanary)) {
		t.Fatal("fixture lost its EXIF block")
	}
	out, err := Process(in)
	if err != nil {
		t.Fatalf("Process = %v", err)
	}
	if bytes.Contains(out, []byte("Exif")) || bytes.Contains(out, []byte("GPS-CANARY")) {
		t.Fatal("metadata survived the re-encode")
	}
}

func TestProcessCropsTheCentre(t *testing.T) {
	// Three 100 px bands, red | green | blue: the centred square is all green.
	src := image.NewRGBA(image.Rect(0, 0, 300, 100))
	bands := []color.RGBA{{R: 0xFF, A: 0xFF}, {G: 0xFF, A: 0xFF}, {B: 0xFF, A: 0xFF}}
	for y := range 100 {
		for x := range 300 {
			src.Set(x, y, bands[x/100])
		}
	}
	out, err := Process(encodePNG(t, src))
	if err != nil {
		t.Fatalf("Process = %v", err)
	}
	img := requireThumbnail(t, out)
	edge := config.AvatarSide - 1
	for _, p := range []image.Point{{0, 0}, {edge, 0}, {config.AvatarSide / 2, config.AvatarSide / 2}, {0, edge}, {edge, edge}} {
		if !greenDominant(img.At(p.X, p.Y)) {
			t.Fatalf("pixel %v = %v, want green (the centre band)", p, img.At(p.X, p.Y))
		}
	}
}

func greenDominant(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return g > 2*r && g > 2*b
}

func TestTransparentPNGLandsOnWhite(t *testing.T) {
	out, err := Process(encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 50, 50))))
	if err != nil {
		t.Fatalf("Process = %v", err)
	}
	img := requireThumbnail(t, out)
	if r, g, b, _ := img.At(config.AvatarSide/2, config.AvatarSide/2).RGBA(); r < 0xF000 || g < 0xF000 || b < 0xF000 {
		t.Fatalf("transparent pixel became %d,%d,%d, want white", r>>8, g>>8, b>>8)
	}
}

func TestDecoderPanicIsNoPhoto(t *testing.T) {
	in := encodePNG(t, gradient(32, 32))
	saved := decoders[formatPNG]
	t.Cleanup(func() { decoders[formatPNG] = saved })

	decoders[formatPNG] = decoder{config: saved.config, decode: func(io.Reader) (image.Image, error) { panic("decoder bug") }}
	_, err := Process(in)
	requireNoPhoto(t, err, ErrDecode)

	decoders[formatPNG] = decoder{config: func(io.Reader) (image.Config, error) { panic("header bug") }, decode: saved.decode}
	_, err = Process(in)
	requireNoPhoto(t, err, ErrDecode)
}

// A decoder that returns more than its header promised is caught by the
// re-check of the decoded bounds (R-IN-5, MUST).
func TestDecodedBoundsRechecked(t *testing.T) {
	in := encodePNG(t, gradient(32, 32))
	saved := decoders[formatPNG]
	t.Cleanup(func() { decoders[formatPNG] = saved })
	decoders[formatPNG] = decoder{config: saved.config, decode: func(io.Reader) (image.Image, error) {
		return image.NewGray(image.Rect(0, 0, config.AvatarMaxSide+1, 1)), nil
	}}
	_, err := Process(in)
	requireNoPhoto(t, err, ErrBounds)
}
