package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

func TestStatusText(t *testing.T) {
	cases := []struct {
		status view.Status
		want   string
	}{
		{view.Status{State: domain.StateReady}, statusConnected},
		{view.Status{State: domain.StateConnecting}, statusConnecting},
		{view.Status{State: domain.StateConnecting, Cause: domain.CauseNetwork}, statusOffline},
		{view.Status{State: domain.StateReconnecting}, statusReconnecting},
		{view.Status{State: domain.StateReconnecting, Cause: domain.CauseNetwork}, statusOffline},
		{view.Status{State: domain.StateError, Cause: domain.CauseNetwork}, statusOffline},
		{view.Status{State: domain.StateError, Cause: domain.CauseServer}, statusError},
		{view.Status{State: domain.StateReady, Cause: domain.CauseNetwork}, statusConnected},
		{view.Status{State: domain.StatePhoneOffline}, statusPhoneOffline},
		{view.Status{State: domain.StateActiveElsewhere, Cause: domain.CauseStartedPaused}, view.PausedText},
		{view.Status{State: domain.StateActiveElsewhere, Cause: domain.CauseDisplaced}, view.PausedText},
		{view.Status{State: domain.StateActiveElsewhere, Cause: domain.CauseTakeOverFailed}, view.PausedText},
		{view.Status{State: domain.StateTakingOver}, "Taking over…"},
		{view.Status{State: domain.StateError}, statusError},
		{view.Status{State: domain.StateUnpaired}, statusUnpaired},
	}
	for _, c := range cases {
		if got, _ := statusText(c.status); got != c.want {
			t.Errorf("%v cause=%v: got %q, want %q", c.status.State, c.status.Cause, got, c.want)
		}
	}
}

func TestUseHere(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	bar := h.shell.status
	if !bar.useHere.Hidden {
		t.Fatal("Use here shown while Ready")
	}
	h.backend.SetState(domain.StateActiveElsewhere)
	h.waitFor("Use here", func() bool { return !bar.useHere.Hidden })
	if bar.label.Text != view.PausedText {
		t.Fatalf("label = %q", bar.label.Text)
	}
	test.Tap(bar.useHere)
	h.waitFor("Ready again", func() bool { return bar.label.Text == statusConnected && bar.useHere.Hidden })
}

func TestSavedSessionLaunchOffersUseHere(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, StartPaused: true})
	h.queue.drain()
	if h.shell.main == nil || h.shell.status.useHere.Hidden ||
		h.shell.status.label.Text != view.PausedText ||
		!containsText(visibleTexts(h.window), view.PausedText) {
		t.Fatal("saved session must visibly start paused with Use here")
	}
	if connects, claims := h.backend.SessionClaims(); connects != 0 || claims != 0 {
		t.Fatalf("saved session connected before Use here: connects=%d claims=%d", connects, claims)
	}
	test.Tap(h.shell.status.useHere)
	h.waitFor("UseHere called", func() bool {
		connects, claims := h.backend.SessionClaims()
		return connects == 1 && claims == 1 && h.backend.Status().State == domain.StateReady
	})
}

func TestTakingOverAndFailureNotice(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, StartPaused: true})
	h.queue.drain()
	h.backend.SetState(domain.StateTakingOver)
	h.waitFor("take-over activity", func() bool {
		return h.shell.status.label.Text == statusTakingOver &&
			!h.shell.status.activity.Hidden && h.shell.status.useHere.Hidden
	})
	h.backend.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseTakeOverFailed)
	h.waitFor("take-over failure", func() bool {
		return h.shell.status.activity.Hidden && !h.shell.status.useHere.Hidden &&
			containsText(visibleTexts(h.window), view.TakeOverFailedText)
	})
}

func TestUseHereFailureReturnsToPaused(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, StartPaused: true})
	h.queue.drain()
	h.backend.FailNextTakeOver()
	test.Tap(h.shell.status.useHere)
	h.waitFor("take-over failure", func() bool {
		st := h.backend.Status()
		return st.State == domain.StateActiveElsewhere && st.Cause == domain.CauseTakeOverFailed &&
			!h.shell.status.useHere.Hidden && containsText(visibleTexts(h.window), view.TakeOverFailedText)
	})
}

func TestBanners(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.SetBanners(view.BannerSessionNotSaved, view.BannerCacheMemoryOnly)
	h.waitFor("two banners", func() bool { return len(h.shell.banners.root.Objects) == 2 })
	h.backend.SetBanners()
	h.waitFor("no banner", func() bool { return len(h.shell.banners.root.Objects) == 0 })
}

// Every banner must have text: an empty banner would hide a warning the
// user must see (docs/security.md R-CA-7, R-KC-4/5).
func TestEveryBannerHasText(t *testing.T) {
	for b := view.Banner(0); b < view.BannerCount; b++ {
		if bannerText(b) == "" {
			t.Errorf("banner %d has no text", b)
		}
	}
}
