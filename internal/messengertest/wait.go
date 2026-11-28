package messengertest

import (
	"context"
	"testing"
	"time"

	"messages-native/internal/domain"
)

// Timeouts are generous so the suite also fits a live backend (gmclient with
// a real phone). PairingTimeout leaves time for a human to scan the QR code.
const (
	EventTimeout   = 15 * time.Second
	PairingTimeout = 2 * time.Minute
)

// awaitEvent reads events until match returns true, and returns that event.
// Events that do not match are discarded.
func awaitEvent(t *testing.T, m domain.Messenger, match func(domain.Event) bool) domain.Event {
	t.Helper()
	timeout := time.NewTimer(EventTimeout)
	defer timeout.Stop()
	for {
		select {
		case ev, ok := <-m.Events():
			if !ok {
				t.Fatal("Events channel closed while waiting for an event")
			}
			if match(ev) {
				return ev
			}
		case <-timeout.C:
			t.Fatalf("no matching event within %s", EventTimeout)
		}
	}
}

// awaitState waits for a ConnStateChanged to the given state, and checks
// that it carries no failure cause (the suite only drives healthy paths).
func awaitState(t *testing.T, m domain.Messenger, want domain.ConnState) {
	t.Helper()
	ev := awaitEvent(t, m, func(ev domain.Event) bool {
		changed, ok := ev.(domain.ConnStateChanged)
		return ok && changed.State == want
	})
	if cause := ev.(domain.ConnStateChanged).Cause; cause != domain.CauseNone {
		t.Fatalf("state %s reported with cause %s on a healthy path", want, cause)
	}
}

func isSessionChanged(ev domain.Event) bool {
	_, ok := ev.(domain.SessionChanged)
	return ok
}

// testContext returns a context cancelled when the test ends.
func testContext(t *testing.T, timeout time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	return ctx
}
