package main

import (
	"errors"
	"testing"

	"messages-native/internal/app"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

// The benchmark must open its UI with a usable synthetic session. Otherwise
// the first-click guard leaves results.tsv empty after capturing Paused.
func TestSyntheticRunReadiesSessionBeforeWindow(t *testing.T) {
	dir := t.TempDir()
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
	if convs := ctrl.Conversations(); len(convs) < 3 {
		t.Fatalf("synthetic cache not ready before window: %d conversations", len(convs))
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
