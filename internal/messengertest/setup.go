package messengertest

import (
	"testing"

	"messages-native/internal/domain"
)

// Page sizes used by the suite; small, so a short history still exercises limits.
const (
	conversationLimit = 25
	messageLimit      = 50
	tinyLimit         = 1
	pagingPairLimit   = 2
)

// fresh builds a new, unpaired Messenger closed at the end of the test.
func fresh(t *testing.T, newMessenger func(t *testing.T) domain.Messenger) domain.Messenger {
	t.Helper()
	m := newMessenger(t)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// pair runs StartPairing to success and checks the update sequence.
func pair(t *testing.T, m domain.Messenger) {
	t.Helper()
	updates, err := m.StartPairing(testContext(t, PairingTimeout))
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	sawQR := false
	for update := range updates {
		switch update.Step {
		case domain.PairingQR:
			if update.QR.IsEmpty() {
				t.Fatal("PairingQR update without a QR code")
			}
			sawQR = true
		case domain.PairingSucceeded:
			if !sawQR {
				t.Fatal("pairing succeeded before any QR code")
			}
			drainClosed(t, updates)
			return
		case domain.PairingFailed:
			t.Fatalf("pairing failed: %v", update.Err)
		}
	}
	t.Fatal("pairing channel closed without a result")
}

// drainClosed checks that nothing follows the final pairing update.
func drainClosed(t *testing.T, updates <-chan domain.PairingUpdate) {
	t.Helper()
	for update := range updates {
		t.Fatalf("update after the final pairing result: step %d", update.Step)
	}
}

// pairAndConnect brings a fresh Messenger to StateReady.
func pairAndConnect(t *testing.T, newMessenger func(t *testing.T) domain.Messenger) domain.Messenger {
	t.Helper()
	m := fresh(t, newMessenger)
	pair(t, m)
	if err := m.Connect(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitState(t, m, domain.StateReady)
	return m
}
