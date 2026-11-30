package avatar

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"messages-native/internal/config"
)

// FuzzProcess runs the whole pipeline on arbitrary bytes: it must never
// panic, and anything it accepts must be one of our thumbnails.
func FuzzProcess(f *testing.F) {
	f.Add(encodeJPEG(f, gradient(96, 96)))
	f.Add(encodePNG(f, gradient(64, 48)))
	f.Add(encodePNG(f, gradient16(32, 32)))
	f.Add(withEXIF(encodeJPEG(f, gradient(40, 40))))
	f.Add(doubleSOF(f, encodeJPEG(f, gradient(16, 16)), 2000, 2000))
	f.Add(bombPNG(60000, 60000))
	f.Add(encodeGIF(f, gradient(8, 8)))
	f.Add([]byte{})
	for _, name := range []string{fixtureProgressiveJPEG, fixtureInterlacedPNG} {
		if b, err := os.ReadFile(filepath.Join("testdata", name)); err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		out, err := Process(in)
		if err != nil {
			if !errors.Is(err, ErrNoPhoto) || out != nil {
				t.Fatalf("rejection = %v with %d bytes", err, len(out))
			}
			return
		}
		if len(out) > config.AvatarMaxStoredBytes || !bytes.HasPrefix(out, magicJPEG) {
			t.Fatalf("accepted output is %d bytes, prefix %x", len(out), out[:min(len(out), len(magicJPEG))])
		}
		if _, err := Decode(out); err != nil {
			t.Fatalf("Decode(own output) = %v", err)
		}
	})
}
