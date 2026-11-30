package avatar

import (
	"bytes"
	"testing"

	"messages-native/internal/config"
)

func TestDecodeAcceptsOnlyOurThumbnails(t *testing.T) {
	ours, err := Process(encodeJPEG(t, gradient(200, 200)))
	if err != nil {
		t.Fatalf("Process = %v", err)
	}
	requireThumbnail(t, ours)

	cases := []struct {
		name string
		in   []byte
		want error
	}{
		{"empty", nil, ErrEmpty},
		{"PNG", encodePNG(t, gradient(config.AvatarSide, config.AvatarSide)), ErrFormat},
		{"JPEG of another size", encodeJPEG(t, gradient(config.AvatarSide+1, config.AvatarSide)), ErrBounds},
		{"over the stored cap", append(bytes.Clone(ours), make([]byte, config.AvatarMaxStoredBytes)...), ErrTooLarge},
		{"truncated", ours[:len(ours)/2], ErrDecode},
		{"bomb", bombPNG(60000, 60000), ErrFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			img, err := Decode(c.in)
			if img != nil {
				t.Fatal("Decode returned an image for a rejected input")
			}
			requireNoPhoto(t, err, c.want)
		})
	}
}
