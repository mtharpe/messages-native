package fake_test

import (
	"context"
	"testing"
	"time"

	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

const waitTimeout = 5 * time.Second

// fixedNow is the clock of every fake in these tests.
var fixedNow = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func newReady(t *testing.T) *fake.Messenger {
	t.Helper()
	m := fake.New(fake.Options{Paired: true, Now: func() time.Time { return fixedNow }})
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	next(t, m) // Connecting
	next(t, m) // Ready
	return m
}

func next(t *testing.T, m domain.Messenger) domain.Event {
	t.Helper()
	select {
	case ev, ok := <-m.Events():
		if !ok {
			t.Fatal("Events closed")
		}
		return ev
	case <-time.After(waitTimeout):
		t.Fatal("no event")
		return nil
	}
}
