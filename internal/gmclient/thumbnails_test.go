package gmclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

func thumbIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("participant-%02d", i)
	}
	return ids
}

// A refused request never reaches the phone.
func TestThumbnailsBatchPlusOneRefusedWithoutNetwork(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	before := ph.networkCalls.Load()
	_, err := c.ParticipantThumbnails(context.Background(), thumbIDs(config.AvatarBatchSize+1))
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("batch+1: err %v, want ErrInvalidArgument", err)
	}
	if _, err := c.ParticipantThumbnails(context.Background(), nil); err != nil {
		t.Fatalf("no IDs: %v", err)
	}
	if got := ph.networkCalls.Load(); got != before {
		t.Fatalf("%d network calls for refused or empty requests", got-before)
	}
	if _, err := c.ParticipantThumbnails(context.Background(), thumbIDs(config.AvatarBatchSize)); err != nil {
		t.Fatalf("full batch: %v", err)
	}
	ph.mu.Lock()
	defer ph.mu.Unlock()
	if len(ph.thumbCalls) != 1 || len(ph.thumbCalls[0]) != config.AvatarBatchSize {
		t.Fatalf("phone calls %d; want one call of %d IDs", len(ph.thumbCalls), config.AvatarBatchSize)
	}
}

// R-IN-5: an unrequested ID, an oversized entry, an empty one and a later
// duplicate never come back; the requested photo does, unchanged.
func TestThumbnailsKeepOnlyWhatWasAsked(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	photo := []byte("\xFF\xD8\xFFphoto")
	entry := func(id string, img []byte) *gmproto.GetThumbnailResponse_Thumbnail {
		return &gmproto.GetThumbnailResponse_Thumbnail{Identifier: id, Data: &gmproto.ThumbnailData{ImageBuffer: img}}
	}
	ph.mu.Lock()
	ph.thumbs = []*gmproto.GetThumbnailResponse_Thumbnail{
		entry("asked", photo),
		entry("asked", []byte("\xFF\xD8\xFFreplacement")),
		entry("not-asked", photo),
		entry("big", make([]byte, config.AvatarMaxInputBytes+1)),
		entry("at-cap", make([]byte, config.AvatarMaxInputBytes)),
		entry("empty", nil),
		{Identifier: "no-data"},
	}
	ph.mu.Unlock()

	got, err := c.ParticipantThumbnails(context.Background(), []string{"asked", "big", "at-cap", "empty", "no-data"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !bytes.Equal(got["asked"], photo) || len(got["at-cap"]) != config.AvatarMaxInputBytes {
		t.Fatalf("answer has %d entries; want the first photo for \"asked\" and the at-cap entry", len(got))
	}
}

// An unknown participant must not log the user out.
func TestThumbnailsNotFoundIsNotRevoked(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	ph.mu.Lock()
	ph.thumbErr = events.ErrRequestedEntityNotFound
	ph.mu.Unlock()
	_, err := c.ParticipantThumbnails(context.Background(), []string{"someone"})
	if !errors.Is(err, domain.ErrProtocol) || errors.Is(err, domain.ErrSessionRevoked) {
		t.Fatalf("err %v; want ErrProtocol, not ErrSessionRevoked", err)
	}
}

func TestConvertParticipantHasContact(t *testing.T) {
	contact, _ := convertParticipant(&gmproto.Participant{ID: &gmproto.SmallInfo{ParticipantID: "p"}, ContactID: "c"})
	number, _ := convertParticipant(&gmproto.Participant{ID: &gmproto.SmallInfo{ParticipantID: "q"}})
	if !contact.HasContact || number.HasContact {
		t.Fatalf("HasContact: contact %v, number %v; want true, false", contact.HasContact, number.HasContact)
	}
}
