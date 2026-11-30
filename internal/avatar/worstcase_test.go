package avatar

import (
	"os"
	"path/filepath"
	"testing"

	"messages-native/internal/config"
)

// The two decoders with the largest transient allocation at the limits
// (§13.3 step 7). Go's encoders cannot write either format, so the fixtures
// are checked in: smooth 1,024² gradients made with ImageMagick, metadata
// stripped (testdata/README.md says how).
const (
	fixtureProgressiveJPEG = "progressive-444-1024.jpg"
	fixtureInterlacedPNG   = "adam7-rgba16-1024.png"
	// worstCaseCeiling is the pinned bound of one decode: about 15–16 MiB
	// for the decoder plus the scaler's 3.75 MiB, with room for the reader.
	worstCaseCeiling = 21 * mib
	// worstCaseFloor proves the fixture really takes the expensive path
	// (coefficients kept, or one image per pass), not the cheap one.
	worstCaseFloor = 15 * mib
)

func TestWorstCaseDecodesArePinned(t *testing.T) {
	for _, name := range []string{fixtureProgressiveJPEG, fixtureInterlacedPNG} {
		t.Run(name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			if len(in) > config.AvatarMaxInputBytes {
				t.Fatalf("fixture is %d bytes, over the input cap", len(in))
			}
			var out []byte
			got := allocated(func() { out, err = Process(in) })
			if err != nil {
				t.Fatalf("Process = %v; both formats are accepted (architect, 2026-11-30)", err)
			}
			requireThumbnail(t, out)
			t.Logf("%s: %.1f MiB allocated", name, float64(got)/mib)
			if got < worstCaseFloor || got > worstCaseCeiling {
				t.Fatalf("allocated %d bytes, want %d..%d", got, worstCaseFloor, worstCaseCeiling)
			}
		})
	}
}
