package avatar

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"runtime"
	"testing"
)

// Fixture generators for docs/architecture.md §13.6. Everything is built in
// memory: no image file is checked in.

const fixtureQuality = 90

func gradient(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(x + y), A: 0xFF})
		}
	}
	return img
}

func noise(w, h int) *image.RGBA {
	r := rand.New(rand.NewPCG(1, 2))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.Uint32())
	}
	return img
}

func encodeJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: fixtureQuality}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeGIF(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// bombPNG is a valid PNG header declaring width × height, with one empty
// IDAT: DecodeConfig accepts it, a decoder would allocate the whole canvas.
func bombPNG(width, height uint32) []byte {
	var b bytes.Buffer
	b.Write(magicPNG)
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], width)
	binary.BigEndian.PutUint32(ihdr[4:], height)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	writeChunk(&b, "IHDR", ihdr)
	writeChunk(&b, "IDAT", nil)
	writeChunk(&b, "IEND", nil)
	return b.Bytes()
}

func writeChunk(b *bytes.Buffer, kind string, data []byte) {
	_ = binary.Write(b, binary.BigEndian, uint32(len(data)))
	crc := crc32.NewIEEE()
	crc.Write([]byte(kind))
	crc.Write(data)
	b.WriteString(kind)
	b.Write(data)
	_ = binary.Write(b, binary.BigEndian, crc.Sum32())
}

// sofMarker is baseline SOF0, the one Go's encoder writes.
var sofMarker = []byte{0xFF, 0xC0}

// doubleSOF inserts, after the small image's SOF0, a second SOF0 declaring
// width × height: a header check that stops at the first SOF sees the small one.
func doubleSOF(t testing.TB, small []byte, width, height uint16) []byte {
	t.Helper()
	at := bytes.Index(small, sofMarker)
	if at < 0 {
		t.Fatal("no SOF0 in fixture")
	}
	segLen := int(binary.BigEndian.Uint16(small[at+2:]))
	seg := bytes.Clone(small[at : at+2+segLen])
	binary.BigEndian.PutUint16(seg[5:], height) // marker(2) length(2) precision(1)
	binary.BigEndian.PutUint16(seg[7:], width)
	end := at + 2 + segLen
	out := append(bytes.Clone(small[:end]), seg...)
	return append(out, small[end:]...)
}

// exifCanary is the text of a fake EXIF/GPS block put into an input JPEG.
const exifCanary = "Exif\x00\x00GPS-CANARY-48.8584N-2.2945E"

func withEXIF(jpg []byte) []byte {
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(2+len(exifCanary)))
	app1 = append(app1, exifCanary...)
	out := append(bytes.Clone(jpg[:2]), app1...) // after SOI
	return append(out, jpg[2:]...)
}

// gradient16 is a 16-bit opaque image: png.Encode writes 16-bit RGB for it.
func gradient16(w, h int) *image.RGBA64 {
	img := image.NewRGBA64(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA64(x, y, color.RGBA64{R: uint16(x << 6), G: uint16(y << 6), B: 0x8000, A: 0xFFFF})
		}
	}
	return img
}

// allocated is the heap allocated while fn runs (cumulative, so a lower
// bound of the peak and an upper bound of anything fn keeps).
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}
