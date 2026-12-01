package messengertest

import (
	"errors"
	"testing"

	"messages-native/internal/domain"
)

// PauseControls is the optional test control of a backend that can stage
// another device taking the session (internal/fake). gmclient covers the same
// behaviour in its own tests, driven by its synthetic phone.
type PauseControls interface {
	Displace()
	FailNextTakeOver()
	SessionClaims() (connects, claims int)
}

// pausedMessenger returns a ready Messenger that another device displaced.
func pausedMessenger(t *testing.T, newMessenger factory) (domain.Messenger, PauseControls) {
	t.Helper()
	m := pairAndConnect(t, newMessenger)
	controls, ok := m.(PauseControls)
	if !ok {
		t.Skip("backend has no pause test controls")
	}
	controls.Displace()
	awaitCause(t, m, domain.StateActiveElsewhere, domain.CauseDisplaced)
	return m, controls
}

func awaitCause(t *testing.T, m domain.Messenger, state domain.ConnState, cause domain.ConnCause) {
	t.Helper()
	awaitEvent(t, m, func(ev domain.Event) bool {
		changed, ok := ev.(domain.ConnStateChanged)
		return ok && changed.State == state && changed.Cause == cause
	})
}

// testPausedIsDisconnected: paused keeps the session, refuses Connect and
// queries, and makes no claim on its own (R-MM-3).
func testPausedIsDisconnected(t *testing.T, newMessenger factory, _ config) {
	m, controls := pausedMessenger(t, newMessenger)
	connects, claims := controls.SessionClaims()
	if _, err := m.SessionBlob(); err != nil {
		t.Fatalf("a paused Messenger keeps its session: %v", err)
	}
	ctx := testContext(t, EventTimeout)
	if err := m.Connect(ctx); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("Connect while paused: got %v, want ErrInvalidArgument", err)
	}
	_, err := m.ListConversations(ctx, conversationLimit)
	expectErr(t, "ListConversations while paused", err, domain.ErrNotConnected)
	if c2, k2 := controls.SessionClaims(); c2 != connects || k2 != claims {
		t.Fatalf("a paused Messenger claimed the session: connects %d→%d claims %d→%d", connects, c2, claims, k2)
	}
}

// testUseHereTakesOver: UseHere goes TakingOver then Ready; a failed take-over
// pauses again with CauseTakeOverFailed and can be retried.
func testUseHereTakesOver(t *testing.T, newMessenger factory, _ config) {
	m, controls := pausedMessenger(t, newMessenger)
	controls.FailNextTakeOver()
	ctx := testContext(t, EventTimeout)
	if err := m.UseHere(ctx); err != nil {
		t.Fatalf("UseHere: %v", err)
	}
	awaitEvent(t, m, func(ev domain.Event) bool {
		changed, ok := ev.(domain.ConnStateChanged)
		return ok && changed.State == domain.StateTakingOver
	})
	awaitCause(t, m, domain.StateActiveElsewhere, domain.CauseTakeOverFailed)
	if err := m.UseHere(ctx); err != nil {
		t.Fatalf("UseHere retry: %v", err)
	}
	awaitState(t, m, domain.StateReady)
	if _, err := m.ListConversations(ctx, conversationLimit); err != nil {
		t.Fatalf("ListConversations after the take-over: %v", err)
	}
}
