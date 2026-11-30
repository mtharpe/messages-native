package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"time"

	"messages-native/internal/avatar"
	"messages-native/internal/cache"
)

// photoSourceSide is the side of the generated source picture. It is larger
// than the stored thumbnail, so avatar.Process does real work (decode, crop,
// scale, re-encode) and the stored records have the size of real ones.
const photoSourceSide = 256

// seedPhotos stores one synthetic contact photo for each of the first convs
// conversations (ticket #21 T5). Only generated pictures: no real data. Each
// goes through avatar.Process, the same path a phone's photo takes.
//
// NOTE: today app.hasContact is a shim that returns true. When T1 replaces it
// with domain.Participant.HasContact, conversation() in main.go must set
// HasContact: true on the bench participant, or the photo runs silently fall
// back to initials.
func seedPhotos(store cache.Store, convs int, at time.Time) error {
	for c := 0; c < convs; c++ {
		jpg, err := avatar.Process(syntheticPhoto(c))
		if err != nil {
			return fmt.Errorf("photo %d: %w", c, err)
		}
		if err := store.PutAvatar(participantID(c), jpg, at); err != nil {
			return fmt.Errorf("store photo %d: %w", c, err)
		}
	}
	return nil
}

// syntheticPhoto is a coloured gradient with a different hue per index, as a PNG.
func syntheticPhoto(c int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, photoSourceSide, photoSourceSide))
	for y := 0; y < photoSourceSide; y++ {
		for x := 0; x < photoSourceSide; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8((c*37 + x) % 256),
				G: uint8((c*71 + y) % 256),
				B: uint8((c*13 + x + y) % 256),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err) // encoding into memory cannot fail on a valid image
	}
	return buf.Bytes()
}

func participantID(c int) string { return fmt.Sprintf("bench-p-%03d", c) }
