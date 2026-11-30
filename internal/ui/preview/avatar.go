package preview

import (
	"hash/fnv"
	"image"
	"image/color"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
)

// Preview photos (#21): generated locally, never real pictures. They stand in
// for the Controller's decoded thumbnails, so the UI's photo paths (loading,
// AvatarChanged, "no photo") can be seen and tested without a phone.
const (
	// noPhotoEvery: one 1:1 conversation in this many has "no photo".
	noPhotoEvery = 3
	// headRadiusRatio and headCentreRatio draw a simple head silhouette.
	headRadiusRatio = 0.22
	headCentreRatio = 0.4
	// bodyRadiusRatio and bodyCentreRatio draw the shoulders.
	bodyRadiusRatio = 0.38
	bodyCentreRatio = 1.0
	// lightenBy is how much lighter the silhouette is than the background.
	lightenBy = 90
)

// avatarState is a conversation's preview photo: pending while the
// simulated load runs, then a photo or "no photo" (nil).
type avatarState struct {
	pending bool
	img     image.Image
}

// Avatar implements view.Backend like the Controller: never blocks; a miss
// starts a load and AvatarChanged follows if a photo arrives. Groups and
// one conversation in noPhotoEvery have no photo. Off unless Options.Photos.
func (b *Backend) Avatar(convID string) image.Image {
	if !b.opts.Photos {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.avatarCalls[convID]++
	if st, ok := b.avatars[convID]; ok {
		return st.img
	}
	b.avatars[convID] = &avatarState{pending: true}
	hasPhoto := b.hasPhotoLocked(convID)
	b.wg.Add(1)
	go b.loadAvatar(convID, hasPhoto)
	return nil
}

// AvatarCalls is how many times the UI asked for convID's photo (tests).
func (b *Backend) AvatarCalls(convID string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.avatarCalls[convID]
}

// HasPhoto reports whether convID gets a photo once loaded (tests).
func (b *Backend) HasPhoto(convID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opts.Photos && b.hasPhotoLocked(convID)
}

func (b *Backend) hasPhotoLocked(convID string) bool {
	for _, c := range b.convs {
		if c.ID == convID {
			return !c.IsGroup && idHash(convID)%noPhotoEvery != 0
		}
	}
	return false
}

// loadAvatar simulates the Controller's worker: wait, then store the photo
// and tell the UI. "No photo" sends nothing, as the Controller does.
func (b *Backend) loadAvatar(convID string, hasPhoto bool) {
	defer b.wg.Done()
	if b.opts.PhotoDelay > 0 {
		select {
		case <-b.done:
			return
		case <-time.After(b.opts.PhotoDelay):
		}
	}
	var img image.Image
	if hasPhoto {
		img = generatePhoto(convID)
	}
	b.mu.Lock()
	b.avatars[convID] = &avatarState{img: img}
	b.mu.Unlock()
	if img != nil {
		b.notify(view.Change{Kind: view.AvatarChanged, ConvID: convID})
	}
}

// generatePhoto draws a config.AvatarSide square: a coloured background
// and a lighter head-and-shoulders silhouette, both chosen from convID.
func generatePhoto(convID string) image.Image {
	side := config.AvatarSide
	h := idHash(convID)
	bg := color.RGBA{R: uint8(h), G: uint8(h >> 8), B: uint8(h >> 16), A: 0xff}
	fg := color.RGBA{R: lighten(bg.R), G: lighten(bg.G), B: lighten(bg.B), A: 0xff}
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	s := float64(side)
	inDisc := func(x, y, cx, cy, r float64) bool { return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r }
	for y := range side {
		for x := range side {
			fx, fy := float64(x), float64(y)
			c := bg
			if inDisc(fx, fy, s/2, s*headCentreRatio, s*headRadiusRatio) ||
				inDisc(fx, fy, s/2, s*bodyCentreRatio, s*bodyRadiusRatio) {
				c = fg
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func lighten(v uint8) uint8 { return uint8(min(int(v)+lightenBy, 0xff)) }

func idHash(id string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return h.Sum32()
}
