package messengertest

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"testing"

	limits "messages-native/internal/config"
	"messages-native/internal/domain"
)

// Contact photos, docs/architecture.md §13.2 and R-IN-5.

func testThumbnailsNeedConnection(t *testing.T, newMessenger factory, _ config) {
	m := fresh(t, newMessenger)
	ctx := testContext(t, EventTimeout)
	_, err := m.ParticipantThumbnails(ctx, []string{"p-1"})
	expectErr(t, "ParticipantThumbnails before connect", err, domain.ErrNotConnected)
	_ = m.Close()
	_, err = m.ParticipantThumbnails(ctx, []string{"p-1"})
	expectErr(t, "ParticipantThumbnails after Close", err, domain.ErrClosed)
}

func testThumbnailsRequestLimits(t *testing.T, newMessenger factory, cfg config) {
	m := pairAndConnect(t, newMessenger)
	ctx := testContext(t, EventTimeout)

	_, err := m.ParticipantThumbnails(ctx, participantIDs(limits.AvatarBatchSize+1))
	expectErr(t, "ParticipantThumbnails(batch+1)", err, domain.ErrInvalidArgument)
	_, err = m.ParticipantThumbnails(ctx, []string{"p-1", ""})
	expectErr(t, "ParticipantThumbnails(empty ID)", err, domain.ErrInvalidArgument)
	none, err := m.ParticipantThumbnails(ctx, nil)
	if err != nil || len(none) != 0 {
		t.Fatalf("ParticipantThumbnails(no IDs) = %d entries, err %v; want none", len(none), err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = m.ParticipantThumbnails(cancelled, []string{"p-1"})
	expectErr(t, "ParticipantThumbnails with cancelled ctx", err, context.Canceled)
	if cfg.live {
		return // never ask a real phone about made-up participants
	}

	full := participantIDs(limits.AvatarBatchSize)
	answer, err := m.ParticipantThumbnails(ctx, full)
	if err != nil {
		t.Fatalf("ParticipantThumbnails(batch of %d): %v", len(full), err)
	}
	checkOnlyRequested(t, answer, full)
}

// testThumbnailsTrustOnlyTheRequest scripts a hostile phone answer: entries
// that were not requested and oversized or empty entries never come back; the
// rest come back byte for byte (the port does not decode).
func testThumbnailsTrustOnlyTheRequest(t *testing.T, newMessenger factory, cfg config) {
	if cfg.thumbPhone == nil {
		t.Skip("the backend under test cannot script the phone's answer")
	}
	m := pairAndConnect(t, newMessenger)
	phoneAnswer := HostileThumbnails()
	cfg.thumbPhone(m, phoneAnswer)

	var requested []string
	for name := range phoneAnswer {
		if name != FixtureUnrequested {
			requested = append(requested, name)
		}
	}
	slices.Sort(requested)
	answer, err := m.ParticipantThumbnails(testContext(t, EventTimeout), requested)
	if err != nil {
		t.Fatalf("ParticipantThumbnails: %v", err)
	}
	checkOnlyRequested(t, answer, requested)
	for _, dropped := range []string{FixtureUnrequested, FixtureOversizeJPEG} {
		if _, ok := answer[dropped]; ok {
			t.Fatalf("entry %q was not dropped", dropped)
		}
	}
	if len(answer[FixtureEmpty]) != 0 {
		t.Fatal("an empty entry came back with bytes")
	}
	fixtures := HostileThumbnails()
	for _, name := range requested {
		want := fixtures[name]
		if len(want) == 0 || len(want) > limits.AvatarMaxInputBytes {
			continue
		}
		if !bytes.Equal(answer[name], want) {
			t.Fatalf("entry %q: got %d bytes, want the phone's %d bytes unchanged", name, len(answer[name]), len(want))
		}
	}
}

// checkOnlyRequested: no ID outside the request, no entry over the input cap.
func checkOnlyRequested(t *testing.T, answer map[string][]byte, requested []string) {
	t.Helper()
	for id, img := range answer {
		if !slices.Contains(requested, id) {
			t.Fatalf("answer holds an ID that was not requested (%d bytes)", len(img))
		}
		if len(img) > limits.AvatarMaxInputBytes {
			t.Fatalf("an entry of %d bytes passed the %d-byte cap", len(img), limits.AvatarMaxInputBytes)
		}
	}
}

func participantIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("suite-participant-%02d", i)
	}
	return ids
}
