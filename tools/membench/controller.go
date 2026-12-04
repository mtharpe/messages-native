package main

import (
	"context"
	"errors"
	"time"

	"messages-native/internal/app"
	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

var errSyntheticNotReady = errors.New("synthetic session did not become ready")

// benchmarkMessenger keeps the fake transport/state machine but does not add
// its three example conversations to the 200 cached benchmark conversations.
type benchmarkMessenger struct{ *fake.Messenger }

func (benchmarkMessenger) ListConversations(context.Context, int) ([]domain.Conversation, error) {
	return nil, nil
}

// startSyntheticController wires the benchmark's saved fake session before
// the UI opens. The benchmark driver measures only after this returns.
func startSyntheticController(dir string) (*app.Controller, error) {
	ctrl := app.New(app.Deps{
		NewMessenger: func(s domain.SessionData) domain.Messenger {
			return benchmarkMessenger{Messenger: fake.New(fake.Options{Paired: s != nil})}
		},
		Sessions:  &staticSecret{blob: benchSession},
		CacheKeys: &staticKey{},
		CacheDir:  dir,
	})
	ctrl.Start()
	if err := activateSyntheticSession(ctrl); err != nil {
		_ = ctrl.Close()
		return nil, err
	}
	return ctrl, nil
}

// activateSyntheticSession takes only the benchmark's saved fake session.
// Production restores sessions Paused; the benchmark must be Ready before
// starting the window and its paint/scroll measurements.
func activateSyntheticSession(ctrl *app.Controller) error {
	initial := ctrl.Status()
	if !initial.Paired || initial.State != domain.StateActiveElsewhere {
		return errSyntheticNotReady
	}
	updates := make(chan struct{}, 1)
	unsubscribe := ctrl.Subscribe(func(change view.Change) {
		if change.Kind == view.StatusChanged {
			select {
			case updates <- struct{}{}:
			default:
			}
		}
	})
	defer unsubscribe()
	ctrl.UseHere()
	timer := time.NewTimer(config.TakeOverTimeout)
	defer timer.Stop()
	for {
		status := ctrl.Status()
		switch {
		case status.State == domain.StateReady:
			return nil
		case status.State == domain.StateUnpaired:
			return errSyntheticNotReady
		case status.State == domain.StateActiveElsewhere && status.Cause == domain.CauseTakeOverFailed:
			return errSyntheticNotReady
		}
		select {
		case <-updates:
		case <-timer.C:
			return errSyntheticNotReady
		}
	}
}
