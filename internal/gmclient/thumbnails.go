package gmclient

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// ParticipantThumbnails asks the phone for contact photos through libgm's
// GetParticipantThumbnail only (docs/architecture.md §13.1, §13.2). The answer
// is trusted only for what was asked (R-IN-5): entries for IDs outside the
// request and entries over config.AvatarMaxInputBytes are dropped here, before
// any byte leaves the package. Nothing about the photos, the IDs or the
// rejections is logged (R-LG).
func (c *Client) ParticipantThumbnails(ctx context.Context, participantIDs []string) (map[string][]byte, error) {
	requested, err := thumbnailRequest(participantIDs)
	if err != nil {
		return nil, err
	}
	proto, err := c.liveProtocol(ctx)
	if err != nil {
		return nil, err
	}
	if len(requested) == 0 {
		return map[string][]byte{}, nil
	}
	resp, err := proto.GetParticipantThumbnail(ctx, participantIDs...)
	if err != nil {
		return nil, thumbnailErr(err)
	}
	return filterThumbnails(resp, requested), nil
}

// thumbnailRequest checks the request before any network use and returns the
// set of requested IDs.
func thumbnailRequest(ids []string) (map[string]bool, error) {
	if len(ids) > config.AvatarBatchSize {
		return nil, fmt.Errorf("%w: more than %d participant IDs", domain.ErrInvalidArgument, config.AvatarBatchSize)
	}
	requested := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("%w: empty participant ID", domain.ErrInvalidArgument)
		}
		requested[id] = true
	}
	return requested, nil
}

// filterThumbnails keeps, for each requested ID, the first non-empty image of
// at most config.AvatarMaxInputBytes. A later duplicate never replaces it.
func filterThumbnails(resp *gmproto.GetThumbnailResponse, requested map[string]bool) map[string][]byte {
	out := make(map[string][]byte, len(requested))
	for _, entry := range resp.GetThumbnail() {
		id := entry.GetIdentifier()
		img := entry.GetData().GetImageBuffer()
		if !requested[id] || len(img) == 0 || len(img) > config.AvatarMaxInputBytes {
			continue
		}
		if _, seen := out[id]; seen {
			continue
		}
		out[id] = img
	}
	return out
}

// thumbnailErr maps a failed photo request. "Not found" is not taken as a
// revoked session here, unlike on the other calls: an unknown participant
// must never log the user out. A revoked session still shows on the
// connection itself.
func thumbnailErr(err error) error {
	if errors.Is(err, events.ErrRequestedEntityNotFound) {
		return fmt.Errorf("%w (%s)", domain.ErrProtocol, classNotFound)
	}
	return wrapErr(err)
}
