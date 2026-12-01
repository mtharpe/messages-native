package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

func TestAccountMenuDisabledWhileUnpaired(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()
	if !h.shell.account.logout.Disabled || !h.shell.account.clearCache.Disabled {
		t.Fatal("Log out / Clear cache enabled while unpaired")
	}
	menu := h.window.MainMenu()
	if menu == nil || menu.Items[0] != h.shell.account.menu {
		t.Fatal("the Account menu is not the first menu of the window")
	}
}

func TestUnpairedPreservedCacheCanBeClearedOnlyAfterConfirmation(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()
	h.backend.SetPreservedCache(true)
	h.waitFor("preserved cache notice", func() bool {
		return !h.shell.account.clearCache.Disabled &&
			containsText(visibleTexts(h.window), bannerPreservedCache)
	})
	if !h.shell.account.logout.Disabled || h.backend.PendingOutbox() != 0 {
		t.Fatal("the unpaired preserved cache must not imply a current session or outbox")
	}
	h.shell.account.clearCache.Action()
	if !strings.Contains(h.shell.confirmer.body, preservedOutboxText) ||
		!strings.Contains(h.shell.confirmer.body, clearUnpairedBody) {
		t.Fatalf("unpaired purge warning is incomplete: %q", h.shell.confirmer.body)
	}
	h.shell.confirmer.dialog.Dismiss()
	h.queue.drain()
	if !h.backend.Status().PreservedCache {
		t.Fatal("cancelled purge removed the preserved cache")
	}
	h.shell.account.clearCache.Action()
	h.shell.confirmer.dialog.Confirm()
	h.waitFor("preserved cache cleared", func() bool {
		return !h.backend.Status().PreservedCache && h.shell.account.clearCache.Disabled &&
			!containsText(visibleTexts(h.window), bannerPreservedCache)
	})
}

func TestDestructiveConfirmationsRecheckPreservedCache(t *testing.T) {
	for _, tc := range []struct {
		name   string
		choose func(*accountMenu)
	}{
		{"clear", func(a *accountMenu) { a.clearCache.Action() }},
		{"logout", func(a *accountMenu) { a.logout.Action() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, preview.Options{Paired: true})
			h.waitReady()
			tc.choose(h.shell.account)
			first := h.shell.confirmer.dialog
			if strings.Contains(h.shell.confirmer.body, preservedOutboxText) {
				t.Fatal("warning shown before any cache was preserved")
			}
			h.backend.SetPreservedCache(true)
			h.queue.drain()
			first.Confirm()
			if h.shell.confirmer.dialog == nil || h.shell.confirmer.dialog == first ||
				!strings.Contains(h.shell.confirmer.body, preservedOutboxText) {
				t.Fatalf("preserved cache appeared but no new warning was shown: %q", h.shell.confirmer.body)
			}
			if !h.backend.Status().PreservedCache || !h.backend.Status().Paired {
				t.Fatal("destructive action ran before renewed confirmation")
			}
		})
	}
}

func TestLogoutWarnsWhenPreservedCacheExists(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.SetPreservedCache(true)
	h.queue.drain()
	h.shell.account.logout.Action()
	if !strings.Contains(h.shell.confirmer.body, preservedOutboxText) {
		t.Fatalf("logout omits preserved-cache loss: %q", h.shell.confirmer.body)
	}
	h.shell.confirmer.dialog.Confirm()
	h.waitFor("logout", func() bool { return !h.backend.Status().Paired })
}

func TestClearConfirmationRefreshesBodyAfterUnpairing(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.SetPreservedCache(true)
	h.queue.drain()
	h.shell.account.clearCache.Action()
	first := h.shell.confirmer.dialog
	if !strings.Contains(h.shell.confirmer.body, clearBody) {
		t.Fatalf("paired confirmation body = %q", h.shell.confirmer.body)
	}
	h.backend.SignOutFatal()
	h.waitFor("unpaired preserved cache", func() bool {
		return !h.backend.Status().Paired && h.backend.Status().PreservedCache
	})
	first.Confirm()
	if h.shell.confirmer.dialog == nil || h.shell.confirmer.dialog == first ||
		!strings.Contains(h.shell.confirmer.body, clearUnpairedBody) {
		t.Fatalf("confirmation did not reflect unpaired state: %q", h.shell.confirmer.body)
	}
	if !h.backend.Status().PreservedCache {
		t.Fatal("cache cleared under stale paired wording")
	}
}

func TestLogoutAsksThenReturnsToPairing(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	acc := h.shell.account
	if acc.logout.Disabled {
		t.Fatal("Log out disabled while paired")
	}
	acc.logout.Action()
	if acc.shell.confirmer.dialog == nil {
		t.Fatal("logout must ask for confirmation")
	}
	acc.shell.confirmer.dialog.Dismiss() // the user cancels: nothing happens
	h.queue.drain()
	if h.shell.main == nil || !h.backend.Status().Paired {
		t.Fatal("cancelled logout still logged out")
	}

	acc.logout.Action()
	acc.shell.confirmer.dialog.Confirm()
	h.waitFor("the pairing screen", func() bool { return h.shell.pairing != nil && h.shell.main == nil })
	if h.backend.pairingCalls.Load() != 0 {
		t.Fatal("pairing started without consent after logout (R-CO-2)")
	}
	if !acc.logout.Disabled {
		t.Fatal("Log out still enabled after logout")
	}
}

func TestClearCacheStatesQueuedLoss(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.backend.SetState(domain.StateReconnecting)
	h.waitFor("Reconnecting", func() bool { return h.shell.status.label.Text == statusReconnecting })
	for _, text := range []string{"first", "second"} {
		h.shell.main.composer.entry.SetText(text)
		h.shell.main.composer.submit()
	}
	h.waitFor("two queued", func() bool { return lastMessage(tv).Status == domain.StatusQueued && h.backend.PendingOutbox() == 2 })

	acc := h.shell.account
	acc.clearCache.Action()
	if acc.shell.confirmer.dialog == nil || !strings.Contains(acc.shell.confirmer.body, "2"+pendingManyText) {
		t.Fatalf("confirmation does not state the loss: %q", acc.shell.confirmer.body)
	}
	acc.shell.confirmer.dialog.Confirm()
	h.waitFor("the cache cleared", func() bool { return h.backend.PendingOutbox() == 0 })
	if h.shell.pairing != nil {
		t.Fatal("clearing the cache must keep the session")
	}
}

func TestPendingText(t *testing.T) {
	if pendingText(0) != "" || pendingText(1) != pendingOneText || pendingText(3) != "3"+pendingManyText {
		t.Fatal("wrong pending-message warning")
	}
}

func TestOfflineLogoutTellsUserToRemoveDevice(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.FailNextUnpair()
	h.shell.account.logout.Action()
	h.shell.confirmer.dialog.Confirm()
	h.waitFor("pairing screen with the banner", func() bool {
		return h.shell.pairing != nil && h.backend.Status().HasBanner(view.BannerUnpairFailed)
	})
	if !containsText(visibleTexts(h.window), "Device pairing") {
		t.Fatal("the user is not told to remove the device on the phone (R-KC-5)")
	}

	pairByPaste(t, h.shell.pairing)
	h.waitReady()
	if h.backend.Status().HasBanner(view.BannerUnpairFailed) {
		t.Fatal("banner kept after pairing again")
	}
}

func TestFatalAuthShowsRepairNotice(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, PairingDelay: longPairing})
	h.waitReady()
	h.backend.SignOutFatal()
	h.waitFor("the re-pair screen", func() bool { return h.shell.pairing != nil })
	pv := h.shell.pairing
	if pv.notice.Hidden || pv.notice.Text != view.GaiaSessionEndedText {
		t.Fatalf("no signed-out notice: %q", pv.notice.Text)
	}
	if h.backend.pairingCalls.Load() != 0 {
		t.Fatal("pairing restarted by itself after a fatal error")
	}
	pairByPaste(t, pv)
	h.waitFor("the notice gone once pairing starts", func() bool { return pv.notice.Hidden })
}

func TestErrorOffersTryAgain(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	bar := h.shell.status
	if !bar.retry.Hidden {
		t.Fatal("Try again shown while Ready")
	}
	h.backend.FailConnection()
	h.waitFor("the error state", func() bool { return !bar.retry.Hidden && bar.label.Text == statusError })
	test.Tap(bar.retry)
	h.waitFor("Ready again", func() bool { return bar.retry.Hidden && bar.label.Text == statusConnected })
}

func TestPhoneOfflineKeepsReadingAndComposing(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.backend.SetState(domain.StatePhoneOffline)
	h.waitFor("phone offline", func() bool { return h.shell.status.label.Text == statusPhoneOffline })
	if h.shell.main == nil || messageCount(tv) == 0 {
		t.Fatal("the cached thread must stay readable")
	}
	c := h.shell.main.composer
	if c.entry.Disabled() {
		t.Fatal("composing must stay possible (outbox)")
	}
	c.entry.SetText("when you're back")
	c.submit()
	h.waitFor("queued", func() bool { return lastMessage(tv).Status == domain.StatusQueued })
}

func containsText(texts []string, sub string) bool {
	for _, s := range texts {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestConfirmAsksAgainWhenMoreQueued(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.backend.SetState(domain.StateReconnecting)
	h.waitFor("Reconnecting", func() bool { return h.shell.status.label.Text == statusReconnecting })
	acc := h.shell.account
	acc.clearCache.Action() // nothing queued yet
	first := acc.shell.confirmer.dialog
	h.shell.main.composer.entry.SetText("late")
	h.shell.main.composer.submit()
	h.waitFor("queued", func() bool { return lastMessage(tv).Status == domain.StatusQueued })

	first.Confirm()
	if acc.shell.confirmer.dialog == nil || acc.shell.confirmer.dialog == first || !strings.Contains(acc.shell.confirmer.body, pendingOneText) {
		t.Fatalf("not asked again with the new count: %q", acc.shell.confirmer.body)
	}
	h.queue.drain()
	if h.backend.PendingOutbox() != 1 {
		t.Fatal("cleared without a confirmation of the new loss")
	}
}

func TestLogoutStaysAvailableWhenSessionDeleteFailed(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()
	h.backend.SetBanners(view.BannerSessionDeleteFailed)
	h.waitFor("Log out enabled", func() bool { return !h.shell.account.logout.Disabled })
	if !h.shell.account.clearCache.Disabled {
		t.Fatal("Clear cache must stay disabled while unpaired")
	}
	h.backend.SetBanners()
	h.waitFor("Log out disabled again", func() bool { return h.shell.account.logout.Disabled })
}
