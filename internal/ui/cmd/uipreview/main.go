// Command uipreview runs the UI on the fake backend, with a "Preview" menu
// that forces every connection state, banner and message outcome. It never
// touches the network, the keychain or the disk.
//
//	go run ./internal/ui/cmd/uipreview -paired -history 400
package main

import (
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
	history := flag.Int("history", 0, "synthetic older messages per thread, to test paging")
	pairingDelay := flag.Duration("pairing-delay", 4*time.Second, "how long the fake QR stays up")
	incoming := flag.Duration("incoming", 0, "deliver a fake message at this interval (0: off)")
	flag.Parse()

	backend := preview.New(preview.Options{
		Paired:         *paired,
		HistoryPerConv: *history,
		PairingDelay:   *pairingDelay,
		IncomingEvery:  *incoming,
	})
	defer func() { _ = backend.Close() }()
	ui.RunWith(backend, ui.WithExtraMenus(previewMenu(backend)))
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
		fyne.NewMenuItem("Fail the next unpair (offline logout)", b.FailNextUnpair),
		fyne.NewMenuItem("Fatal auth error (signed out)", func() { go b.SignOutFatal() }),
		fyne.NewMenuItem("Connection error", func() { go b.FailConnection() }),
	)
}
