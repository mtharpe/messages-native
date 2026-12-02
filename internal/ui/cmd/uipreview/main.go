// Command uipreview runs the UI on the fake backend, with a "Preview" menu
// that forces every connection state, banner and message outcome. It never
// touches the network, the keychain or the disk.
//
//	go run ./internal/ui/cmd/uipreview -paired -history 400
package main

import (
	"context"
	"flag"
	"time"

	"fyne.io/fyne/v2"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/ui"
	"messages-native/internal/ui/preview"
)

// previewConvID is the seeded conversation used by the "Receive" item.
const previewConvID = "conv-1"

func main() {
	paired := flag.Bool("paired", false, "start with a session (skip the pairing screen)")
	startPaused := flag.Bool("start-paused", false, "start a paired session paused, as on relaunch")
	history := flag.Int("history", 0, "synthetic older messages per thread, to test paging")
	pairingDelay := flag.Duration("pairing-delay", 4*time.Second, "how long the fake emoji waits before pairing succeeds")
	incoming := flag.Duration("incoming", 0, "deliver a fake message at this interval (0: off)")
	pins := flag.Int("pins", 0, "pin the first N conversations (0-6)")
	extra := flag.Int("extra", 0, "add N fictional conversations to the list")
	photos := flag.Bool("photos", false, "generated contact photos (pins; the list too if built with list photos on)")
	photoDelay := flag.Duration("photo-delay", 500*time.Millisecond, "how long a generated photo takes to arrive")
	scThreads := flag.Int("scenario-threads", 0, "scenario: open N conversations by itself, no mouse (0: off)")
	scScrolls := flag.Int("scenario-scrolls", 4, "scenario: scroll each thread to the top this many times")
	scStep := flag.Duration("scenario-step", 300*time.Millisecond, "scenario: pause between actions")
	scExit := flag.Bool("scenario-exit", false, "scenario: quit when done")
	flag.Parse()

	backend := preview.New(preview.Options{
		Paired:             *paired,
		StartPaused:        *startPaused,
		HistoryPerConv:     *history,
		PairingDelay:       *pairingDelay,
		IncomingEvery:      *incoming,
		Pins:               *pins,
		ExtraConversations: *extra,
		Photos:             *photos,
		PhotoDelay:         *photoDelay,
	})
	defer func() { _ = backend.Close() }()
	opts := []ui.Option{ui.WithExtraMenus(previewMenu(backend))}
	if *scThreads > 0 {
		opts = append(opts, ui.WithScenario(ui.Scenario{
			Threads: *scThreads, ScrollsPerThread: *scScrolls, Step: *scStep, Exit: *scExit,
		}))
	}
	ui.RunWith(backend, opts...)
}

func previewMenu(b *preview.Backend) *fyne.Menu {
	state := func(label string, s domain.ConnState) *fyne.MenuItem {
		return fyne.NewMenuItem(label, func() { go b.SetState(s) })
	}
	return fyne.NewMenu("Preview",
		state("State: Connecting", domain.StateConnecting),
		state("State: Ready", domain.StateReady),
		state("State: Reconnecting", domain.StateReconnecting),
		state("State: Phone offline", domain.StatePhoneOffline),
		state("State: Active elsewhere", domain.StateActiveElsewhere),
		fyne.NewMenuItem("State: Paused (started)", func() { b.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseStartedPaused) }),
		fyne.NewMenuItem("State: Paused (displaced)", func() { b.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseDisplaced) }),
		state("State: Taking over", domain.StateTakingOver),
		fyne.NewMenuItem("State: Paused (take-over failed)", func() { b.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseTakeOverFailed) }),
		fyne.NewMenuItem("Next take-over: fail", b.FailNextTakeOver),
		state("State: Error", domain.StateError),
		state("State: Unpaired (wipe)", domain.StateUnpaired),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Offline (network failure)", func() { go b.GoOffline() }),
		fyne.NewMenuItem("Banners: no keyring", func() {
			b.SetBanners(view.BannerSessionNotSaved, view.BannerCacheMemoryOnly)
		}),
		fyne.NewMenuItem("Banners: save failed", func() { b.SetBanners(view.BannerSessionSaveFailed) }),
		fyne.NewMenuItem("Banners: none", func() { b.SetBanners() }),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Receive a message", func() { _ = b.Receive(previewConvID, "Hello from the preview") }),
		fyne.NewMenuItem("Fail the next send", b.FailNextSend),
		fyne.NewMenuItem("Next send unconfirmed", b.UnconfirmNextSend),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Pinned: 0", func() { b.SetPinCount(0) }),
		fyne.NewMenuItem("Pinned: 1", func() { b.SetPinCount(1) }),
		fyne.NewMenuItem("Pinned: 3", func() { b.SetPinCount(3) }),
		fyne.NewMenuItem("Pinned: 4", func() { b.SetPinCount(4) }),
		fyne.NewMenuItem("Pinned: 6", func() { b.SetPinCount(6) }),
		fyne.NewMenuItem("Fail the next unpair (offline logout)", b.FailNextUnpair),
		fyne.NewMenuItem("Fatal auth error (signed out)", func() { go b.SignOutFatal() }),
		fyne.NewMenuItem("Google ended the session", func() { go b.GaiaLoggedOut() }),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Copy sample cookies (fake values)", func() {
			fyne.CurrentApp().Clipboard().SetContent(preview.SampleCookiePaste)
		}),
		gaiaFailure("Next pairing: wrong emoji", b, domain.ErrWrongEmoji),
		gaiaFailure("Next pairing: phone not tapped in time", b, domain.ErrPairingTimeout),
		gaiaFailure("Next pairing: cookies rejected", b, domain.ErrCookiesRejected),
		gaiaFailure("Next pairing: phone unreachable", b, domain.ErrPhoneUnreachable),
		gaiaFailure("Next pairing: no phone on the account", b, domain.ErrNoPhoneOnAccount),
		gaiaFailure("Next pairing: declined on the phone", b, domain.ErrPairingCancelled),
		gaiaFailure("Next pairing: network timeout", b, context.DeadlineExceeded),
		fyne.NewMenuItem("Connection error", func() { go b.FailConnection() }),
	)
}

func gaiaFailure(label string, b *preview.Backend, err error) *fyne.MenuItem {
	return fyne.NewMenuItem(label, func() { b.FailNextGaiaPairing(err) })
}
