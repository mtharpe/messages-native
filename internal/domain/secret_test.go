package domain_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"messages-native/internal/domain"
)

const canaryQR = "CANARY-QR-secret-key-material"

func TestSecretNeverFormatsItsValue(t *testing.T) {
	s := domain.NewSecret(canaryQR)
	update := domain.PairingUpdate{Step: domain.PairingQR, QR: s}
	outputs := []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q %x", s, s, s, s, s, s),
		fmt.Sprintf("%v %+v %#v", update, update, update), s.String(), s.GoString(),
	}
	encoded, err := json.Marshal(update)
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	outputs = append(outputs, string(encoded))
	for _, out := range outputs {
		if strings.Contains(out, canaryQR) {
			t.Fatalf("secret leaked in %q", out)
		}
	}
	if s.Reveal() != canaryQR || s.IsEmpty() {
		t.Fatal("Reveal must return the value")
	}
}

func TestStateAndStatusNames(t *testing.T) {
	for _, state := range domain.AllConnStates() {
		if state.String() == "Unknown" {
			t.Fatalf("state %d has no name", state)
		}
	}
	if domain.CauseNetwork.String() != "Network" || domain.ConnCause(99).String() != "Unknown" {
		t.Fatal("ConnCause names")
	}
	if domain.ConnState(99).String() != "Unknown" || domain.MessageStatus(99).String() != "Unknown" {
		t.Fatal("unknown values must print Unknown")
	}
	if !domain.StatusDelivered.IsFinal() || !domain.StatusFailed.IsFinal() || domain.StatusSent.IsFinal() {
		t.Fatal("IsFinal")
	}
}

const canaryToken = "CANARY-TOKEN-session-keys"

func TestSessionDataNeverFormatsItsBytes(t *testing.T) {
	data := domain.SessionData(canaryToken)
	wrapped := struct{ Blob domain.SessionData }{data}
	encoded, err := json.Marshal(wrapped)
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	outputs := []string{
		fmt.Sprintf("%v %+v %#v %s %q %x %X", data, data, data, data, data, data, data),
		fmt.Sprintf("%v %+v %#v", wrapped, wrapped, wrapped), fmt.Errorf("save: %v", data).Error(),
		string(encoded),
	}
	for _, out := range outputs {
		if strings.Contains(out, canaryToken) || strings.Contains(out, fmt.Sprintf("%x", canaryToken)) {
			t.Fatalf("session data leaked in %q", out)
		}
	}
	if string([]byte(data)) != canaryToken {
		t.Fatal("conversion to []byte must keep the bytes")
	}
}

func TestNewTmpID(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := domain.NewTmpID()
		if !domain.ValidTmpID(id) {
			t.Fatalf("NewTmpID produced %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate tmp ID %q", id)
		}
		seen[id] = true
	}
	for _, bad := range []string{
		"", "tmp_123456789012", "not-a-uuid",
		"6BA7B810-9DAD-41D1-80B4-00C04FD430C8", // upper case
		"6ba7b810-9dad-11d1-80b4-00c04fd430c8", // version 1, not random
		"{6ba7b810-9dad-41d1-80b4-00c04fd430c8}",
		"urn:uuid:6ba7b810-9dad-41d1-80b4-00c04fd430c8",
	} {
		if domain.ValidTmpID(bad) {
			t.Fatalf("ValidTmpID accepted %q", bad)
		}
	}
}
