package fake

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"maps"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Seeded contact photos (docs/architecture.md §13.6): generated, never a real
// picture. contact-1 has a small JPEG, contact-2 a larger PNG; the group's
// participant has none, as groups keep initials.
const (
	seedJPEGSide = 96
	seedPNGSide  = 512
)

// ParticipantThumbnails answers from the fake phone's photos, with the same
// limits as gmclient: at most config.AvatarBatchSize IDs, none empty; only
// requested IDs, only non-empty entries of at most config.AvatarMaxInputBytes.
func (m *Messenger) ParticipantThumbnails(ctx context.Context, participantIDs []string) (map[string][]byte, error) {
	if err := checkThumbnailRequest(participantIDs); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.guard(ctx); err != nil {
		return nil, err
	}
	if !m.isConnected() {
		return nil, domain.ErrNotConnected
	}
	m.seedThumbnailsLocked()
	out := make(map[string][]byte, len(participantIDs))
	for _, id := range participantIDs {
		img := m.thumbs[id]
		if len(img) == 0 || len(img) > config.AvatarMaxInputBytes {
			continue
		}
		out[id] = bytes.Clone(img) // the caller may clear its copy
	}
	return out, nil
}

// SetThumbnails replaces the phone's photos with a copy of answer, raw:
// tests put hostile bytes here (messengertest.HostileThumbnails).
func (m *Messenger) SetThumbnails(answer map[string][]byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.thumbs = make(map[string][]byte, len(answer))
	for id, img := range answer {
		m.thumbs[id] = bytes.Clone(img)
	}
}

// Thumbnails returns a copy of the phone's photos.
func (m *Messenger) Thumbnails() map[string][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seedThumbnailsLocked()
	return maps.Clone(m.thumbs)
}

// seedThumbnailsLocked builds the seeded photos on first use, so New stays
// cheap. Call with mu held.
func (m *Messenger) seedThumbnailsLocked() {
	if m.thumbs != nil {
		return
	}
	m.thumbs = map[string][]byte{
		"contact-1": generatedJPEG(seedJPEGSide),
		"contact-2": generatedPNG(seedPNGSide),
	}
}

func checkThumbnailRequest(ids []string) error {
	if len(ids) > config.AvatarBatchSize {
		return fmt.Errorf("%w: more than %d participant IDs", domain.ErrInvalidArgument, config.AvatarBatchSize)
	}
	for _, id := range ids {
		if id == "" {
			return fmt.Errorf("%w: empty participant ID", domain.ErrInvalidArgument)
		}
	}
	return nil
}

func generatedImage(side int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 0x80, A: 0xFF})
		}
	}
	return img
}

// generatedJPEG and generatedPNG encode in memory: they cannot fail.
func generatedJPEG(side int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, generatedImage(side), nil)
	return b.Bytes()
}

func generatedPNG(side int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, generatedImage(side))
	return b.Bytes()
}
