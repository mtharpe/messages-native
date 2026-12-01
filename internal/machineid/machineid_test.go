package machineid

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"strings"
	"testing"

	"messages-native/internal/config"
)

func TestBindIsHMACOfTheTrimmedIDUnderTheLabel(t *testing.T) {
	got, ok := bind([]byte("0123456789abcdef0123456789abcdef\n"))
	if !ok {
		t.Fatal("a valid id was refused")
	}
	mac := hmac.New(sha256.New, []byte(config.MachineBindingLabel))
	mac.Write([]byte("0123456789abcdef0123456789abcdef"))
	if !bytes.Equal(got, mac.Sum(nil)) {
		t.Fatal("binding is not HMAC-SHA256(label, id)")
	}
	if config.MachineBindingLabel != "dev.messagesnative.app/machine/v1" {
		t.Fatal("the label changed: every saved session would become foreign")
	}
}

func TestBindNeverContainsTheRawID(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	got, _ := bind([]byte(id))
	if bytes.Contains(got, []byte(id)) || strings.Contains(string(got), id[:8]) {
		t.Fatal("the binding exposes the raw machine id")
	}
}

func TestBindDiffersPerMachine(t *testing.T) {
	a, _ := bind([]byte("machine-a"))
	b, _ := bind([]byte("machine-b"))
	if bytes.Equal(a, b) {
		t.Fatal("two machines share a binding")
	}
}

func TestBindRefusesEmptyAndOversizedIDs(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte(" \n"), bytes.Repeat([]byte("a"), maxIDBytes+1)} {
		if _, ok := bind(raw); ok {
			t.Fatalf("a %d-byte id was accepted", len(raw))
		}
	}
}

func TestBindingOnThisMachineIsStable(t *testing.T) {
	first, ok := Binding()
	if !ok {
		t.Skip("no machine id here")
	}
	second, _ := Binding()
	if !bytes.Equal(first, second) || len(first) != sha256.Size {
		t.Fatal("the binding is not stable")
	}
}
