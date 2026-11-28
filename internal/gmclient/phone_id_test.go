package gmclient

import (
	"errors"
	"strings"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"messages-native/internal/domain"
)

func TestPairedPhoneIDStableAcrossTokenRefresh(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	before, err := c.PairedPhoneID()
	if err != nil || len(before) != phoneIDHexLength {
		t.Fatalf("PairedPhoneID: %q, %v", before, err)
	}
	ph.sessionJSON.Store(`{"tachyon_token":"CANARY-TOKEN-refreshed","mobile":{"sourceID":"phone-device-1"}}`)
	ph.push(&events.AuthTokenRefreshed{})
	awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.SessionChanged); return ok })
	blob, _ := c.SessionBlob()
	if !strings.Contains(string(blob), "refreshed") {
		t.Fatal("the refreshed session was not kept")
	}
	if after, _ := c.PairedPhoneID(); after != before {
		t.Fatalf("phone ID changed on token refresh: %q -> %q", before, after)
	}
}

func TestPairedPhoneIDHashesTheDeviceID(t *testing.T) {
	a, _ := phoneIDFromSession([]byte(`{"mobile":{"sourceID":"someone@example.com"}}`))
	b, _ := phoneIDFromSession([]byte(`{"mobile":{"sourceID":"other-phone"}}`))
	if a == "" || a == b || strings.Contains(a, "example") {
		t.Fatalf("IDs %q / %q: want distinct hashes without the raw value", a, b)
	}
	for _, bad := range []string{`{}`, `{"mobile":{}}`, `CANARY-TOKEN-not-json`} {
		if _, err := phoneIDFromSession([]byte(bad)); !errors.Is(err, domain.ErrSessionCorrupt) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}
