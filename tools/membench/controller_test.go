package main

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"messages-native/internal/app"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

// The benchmark must open its UI with a usable synthetic session. Otherwise
// the first-click guard leaves results.tsv empty after capturing Paused.
func TestSyntheticRunReadiesSessionBeforeWindow(t *testing.T) {
	dir := privateSeedDir(t)
	if err := seed(dir, 3, 2, false); err != nil {
		t.Fatal(err)
	}
	ctrl, err := startSyntheticController(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctrl.Close() }()
	if st := ctrl.Status(); !st.Paired || st.State != domain.StateReady {
		t.Fatalf("benchmark would show a paused/empty result: status=%+v", st)
	}
	settle := time.NewTimer(time.Second)
	defer settle.Stop()
	check := time.NewTicker(5 * time.Millisecond)
	defer check.Stop()
	for {
		convs := ctrl.Conversations()
		if len(convs) != 3 {
			t.Fatalf("synthetic cache has %d conversations, want exactly 3", len(convs))
		}
		for i, conv := range convs {
			want := fmt.Sprintf("bench-conv-%03d", i)
			if conv.ID != want {
				t.Fatalf("conversation %d = %q, want %q", i, conv.ID, want)
			}
		}
		select {
		case <-settle.C:
			return
		case <-check.C:
		}
	}
}

func TestSyntheticRunRejectsFailedTakeOverBeforeWindow(t *testing.T) {
	messenger := fake.New(fake.Options{Paired: true})
	ctrl := app.New(app.Deps{
		NewMessenger: func(domain.SessionData) domain.Messenger { return messenger },
		Sessions:     &staticSecret{blob: benchSession},
		CacheKeys:    &staticKey{},
		CacheDir:     t.TempDir(),
	})
	ctrl.Start()
	defer func() { _ = ctrl.Close() }()
	messenger.FailNextTakeOver()
	if err := activateSyntheticSession(ctrl); !errors.Is(err, errSyntheticNotReady) {
		t.Fatalf("failed fake takeover should stop measurement setup: %v", err)
	}
	if st := ctrl.Status(); st.State != domain.StateActiveElsewhere || st.Cause != domain.CauseTakeOverFailed {
		t.Fatalf("failed takeover status = %+v", st)
	}
}
