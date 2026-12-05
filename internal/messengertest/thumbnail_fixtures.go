package messengertest

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"sync"
)

// Hostile and valid contact-photo answers of docs/architecture.md §13.6, as
// a phone could send them. All are generated in memory: no image file, no
// real picture. The port passes them through untouched (it does not decode);
// internal/avatar is what refuses the hostile ones.

// Fixture names double as the participant IDs the suite requests.
const (
	FixtureSmallJPEG     = "photo-jpeg-96"
	FixtureMediumPNG     = "photo-png-512"
	FixtureBombPNG       = "hostile-bomb-png-60000"
	FixtureTruncatedJPEG = "hostile-truncated-jpeg"
	FixtureGIFAsJPEG     = "hostile-gif-as-jpeg"
	FixtureWebPAsJPEG    = "hostile-webp-as-jpeg"
	FixtureSVGAsJPEG     = "hostile-svg-as-jpeg"
	FixtureOversizeJPEG  = "hostile-jpeg-600k"
	FixtureEmpty         = "hostile-empty"
	FixtureWideJPEG      = "hostile-jpeg-2000x1500"
	FixtureDoubleSOFJPEG = "hostile-jpeg-double-sof"
	FixturePNG16         = "photo-png16-1024"
	// FixtureUnrequested is in the phone's answer but never in a request:
	// every implementation must drop it (R-IN-5).
	FixtureUnrequested = "hostile-unrequested-id"
)

const (
	fixtureQuality      = 90
	oversizeBytes       = 600 << 10
	jpegCommentMaxBytes = 65533 // a COM segment's payload limit
	bombSide            = 60000
	wideWidth           = 2000
	wideHeight          = 1500
	png16Side           = 1024
	doubleSOFSide       = 4096
)

var (
	fixturesOnce sync.Once
	fixtures     map[string][]byte
)

// HostileThumbnails returns a fresh copy of every fixture, keyed by name,
// FixtureUnrequested included. The first call builds them (about a second).
func HostileThumbnails() map[string][]byte {
	fixturesOnce.Do(func() { fixtures = buildFixtures() })
	out := make(map[string][]byte, len(fixtures))
	for name, data := range fixtures {
		out[name] = bytes.Clone(data)
	}
	return out
}

func buildFixtures() map[string][]byte {
	small := encodeJPEG(gradient(96, 96))
	return map[string][]byte{
		FixtureSmallJPEG:     small,
		FixtureMediumPNG:     encodePNG(gradient(512, 512)),
		FixtureBombPNG:       bombPNG(bombSide, bombSide),
		FixtureTruncatedJPEG: bytes.Clone(small[:len(small)/2]),
		FixtureGIFAsJPEG:     encodeGIF(gradient(32, 32)),
		FixtureWebPAsJPEG:    webpHeader(),
		FixtureSVGAsJPEG:     []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`),
		FixtureOversizeJPEG:  padJPEG(small, oversizeBytes),
		FixtureEmpty:         {},
		FixtureWideJPEG:      encodeJPEG(gradient(wideWidth, wideHeight)),
		FixtureDoubleSOFJPEG: doubleSOF(small, doubleSOFSide, doubleSOFSide),
		FixturePNG16:         encodePNG(gradient16(png16Side, png16Side)),
		FixtureUnrequested:   bytes.Clone(small),
	}
}

func gradient(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(x + y), A: 0xFF})
		}
	}
	return img
}

// gradient16 is opaque and 16-bit: png.Encode writes 16-bit RGB for it.
func gradient16(w, h int) *image.RGBA64 {
	img := image.NewRGBA64(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA64(x, y, color.RGBA64{R: uint16(x << 6), G: uint16(y << 6), B: 0x8000, A: 0xFFFF})
		}
	}
	return img
}

// The encoders write to memory and cannot fail on these images.
func encodeJPEG(img image.Image) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: fixtureQuality})
	return b.Bytes()
}

func encodePNG(img image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func encodeGIF(img image.Image) []byte {
	var b bytes.Buffer
	_ = gif.Encode(&b, img, nil)
	return b.Bytes()
}

// webpHeader is the start of a lossy WebP file.
func webpHeader() []byte {
	b := []byte("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	return b
}

var magicPNG = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}

// bombPNG is a valid PNG header declaring width × height, with one empty
// IDAT: a header check sees the size, a decoder would allocate the canvas.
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

// padJPEG keeps jpg valid and grows it past size with comment segments
// inserted after SOI.
func padJPEG(jpg []byte, size int) []byte {
	var pad bytes.Buffer
	for len(jpg)+pad.Len() <= size {
		n := min(jpegCommentMaxBytes, size+1-len(jpg)-pad.Len())
		pad.Write([]byte{0xFF, 0xFE})
		_ = binary.Write(&pad, binary.BigEndian, uint16(n+2))
		pad.Write(bytes.Repeat([]byte{'x'}, n))
	}
	out := append(bytes.Clone(jpg[:2]), pad.Bytes()...)
	return append(out, jpg[2:]...)
}

// doubleSOF inserts, after the image's baseline SOF0, a second SOF0 declaring
// width × height: a header check that stops at the first SOF sees the small one.
func doubleSOF(small []byte, width, height uint16) []byte {
	at := bytes.Index(small, []byte{0xFF, 0xC0})
	if at < 0 {
		panic("messengertest: no SOF0 in the generated JPEG")
	}
	segLen := int(binary.BigEndian.Uint16(small[at+2:]))
	seg := bytes.Clone(small[at : at+2+segLen])
	binary.BigEndian.PutUint16(seg[5:], height) // marker(2) length(2) precision(1)
	binary.BigEndian.PutUint16(seg[7:], width)
	end := at + 2 + segLen
	out := append(bytes.Clone(small[:end]), seg...)
	return append(out, small[end:]...)
}
