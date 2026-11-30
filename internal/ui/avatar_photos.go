package ui

import (
	"image"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// photoSource returns a conversation's contact photo, or nil for initials.
// It never blocks: a miss makes the backend load the photo and send
// AvatarChanged (docs/architecture.md §13.5). Call it only while binding a
// visible cell, since every call tells the backend the photo is wanted.
type photoSource func(domain.Conversation) image.Image

// backendPhotos asks b for photos. Groups keep their initials in v1 (§13.1),
// so they are never asked for.
func backendPhotos(b view.Backend) photoSource {
	return func(c domain.Conversation) image.Image {
		if c.IsGroup || c.ID == "" {
			return nil
		}
		return b.Avatar(c.ID)
	}
}

// photoOf is src(c), or nil when there is no source (tests, initials only).
func (src photoSource) photoOf(c domain.Conversation) image.Image {
	if src == nil {
		return nil
	}
	return src(c)
}
