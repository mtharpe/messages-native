package gmclient

import (
	"context"
	"testing"
	"time"

	"messages-native/internal/domain"
)

const testWait = 5 * time.Second

// pairedClient returns a client that went through pairing, not yet connected.
func pairedClient(t *testing.T, ph *phone, opts Options) *Client {
	t.Helper()
	c := newTestClient(ph, opts)
	t.Cleanup(func() { _ = c.Close() })
	updates, err := c.StartPairing(context.Background())
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	for update := range updates {
		if update.Step == domain.PairingFailed {
			t.Fatalf("pairing failed: %v", update.Err)
		}
	}
	return c
}

// readyClient returns a connected client with its event backlog drained.
func readyClient(t *testing.T, ph *phone) *Client {
	t.Helper()
	c := pairedClient(t, ph, Options{})
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitEvent(t, c, isState(domain.StateReady))
	return c
}

func awaitEvent(t *testing.T, c *Client, match func(domain.Event) bool) domain.Event {
	t.Helper()
	timeout := time.After(testWait)
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok {
				t.Fatal("events closed")
			}
			if match(ev) {
				return ev
			}
		case <-timeout:
			t.Fatal("no matching event")
		}
	}
}

func isState(state domain.ConnState) func(domain.Event) bool {
	return func(ev domain.Event) bool {
		changed, ok := ev.(domain.ConnStateChanged)
		return ok && changed.State == state
	}
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}
