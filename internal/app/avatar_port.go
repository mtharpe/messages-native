package app

import (
	"context"

	"messages-native/internal/domain"
)

// The #21 port (docs/architecture.md §13.2) is protocol-engineer's T1, which
// lands after this worker. Until then the worker reaches it through these
// two shims; once domain has them, each becomes a one-liner:
//   - thumbnailer is Messenger.ParticipantThumbnails (asserted on the Messenger),
//   - hasContact reads Participant.HasContact.
// domain.ErrPhoneNotResponding needs no shim: every error but a cancel, a
// lost connection or a bad request starts the cooldown (avatarBatchFailed).
// Before T1 no Messenger implements thumbnailer, so nothing is ever asked of
// the phone: only already-cached photos could show (and none exist yet).

// thumbnailer asks the phone for contact photos: at most
// config.AvatarBatchSize IDs; raw untrusted bytes for the IDs that have one.
type thumbnailer interface {
	ParticipantThumbnails(ctx context.Context, participantIDs []string) (map[string][]byte, error)
}

// hasContact: the phone reports a contact for p, so a photo may exist.
// Before T1 every participant counts as one (nothing is requested anyway).
func hasContact(domain.Participant) bool { return true }

func (c *Controller) thumbnails() (thumbnailer, bool) {
	t, ok := c.messenger.(thumbnailer)
	return t, ok
}
