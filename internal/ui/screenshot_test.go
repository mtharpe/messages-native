package ui

import (
	"context"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	fynetheme "fyne.io/fyne/v2/theme"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
	mntheme "messages-native/internal/ui/theme"
)

// screenshotDirEnv names the directory the mock screens are written to; the
// test is skipped without it. Run: MN_SCREENSHOT_DIR=/tmp/shots go test -run Screenshots ./internal/ui
const screenshotDirEnv = "MN_SCREENSHOT_DIR"

// variantTheme forces a light or dark variant, as the system setting would.
type variantTheme struct {
	fyne.Theme
	variant fyne.ThemeVariant
}

func (v variantTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return v.Theme.Color(n, v.variant)
}

func TestScreenshots(t *testing.T) {
	dir := os.Getenv(screenshotDirEnv)
	if dir == "" {
		t.Skip(screenshotDirEnv + " not set")
	}
	variants := map[string]fyne.ThemeVariant{"light": fynetheme.VariantLight, "dark": fynetheme.VariantDark}
	for name, variant := range variants {
		shoot := func(t *testing.T, file string, opts preview.Options, setup func(h *harness)) {
			h := newHarness(t, opts)
			fyne.CurrentApp().Settings().SetTheme(variantTheme{mntheme.New(), variant})
			setup(h)
			h.queue.drain()
			h.window.Content().Refresh()
			writePNG(t, filepath.Join(dir, name+"-"+file+".png"), h.window)
		}
		t.Run(name, func(t *testing.T) {
			shoot(t, "1-consent", preview.Options{PairingDelay: longPairing}, func(*harness) {})
			shoot(t, "2a-paste", preview.Options{PairingDelay: longPairing}, func(h *harness) {
				pasteInto(t, h.shell.pairing, preview.SampleCookiePaste)
			})
			shoot(t, "2b-missing-cookies", preview.Options{PairingDelay: longPairing}, func(h *harness) {
				pasteInto(t, h.shell.pairing, canaryPaste([]string{"SID", "HSID"}))
				test.Tap(h.shell.pairing.connect)
				h.waitFor("result", func() bool { return h.shell.pairing.pasteResult.Text != "" })
			})
			shoot(t, "2c-connecting", preview.Options{PairingDelay: longPairing}, func(h *harness) {
				pv := h.shell.pairing
				pasteInto(t, pv, preview.SampleCookiePaste)
				pv.show(stageConnecting) // what the screen shows until the first update
			})
			shoot(t, "2d-emoji", preview.Options{PairingDelay: longPairing}, func(h *harness) {
				pairByPaste(t, h.shell.pairing)
				h.waitFor("emoji", func() bool { return h.shell.pairing.stage == stageEmoji })
			})
			shoot(t, "2e-wrong-emoji", preview.Options{PairingDelay: quickPairing}, func(h *harness) {
				h.backend.FailNextGaiaPairing(domain.ErrWrongEmoji)
				pairByPaste(t, h.shell.pairing)
				h.waitFor("failed", func() bool { return h.shell.pairing.stage == stageFailed })
			})
			shoot(t, "2f-cookies-rejected", preview.Options{PairingDelay: quickPairing}, func(h *harness) {
				h.backend.FailNextGaiaPairing(domain.ErrCookiesRejected)
				pairByPaste(t, h.shell.pairing)
				h.waitFor("failed", func() bool { return h.shell.pairing.stage == stageFailed })
			})
			shoot(t, "2g-network-timeout", preview.Options{PairingDelay: quickPairing}, func(h *harness) {
				h.backend.FailNextGaiaPairing(context.DeadlineExceeded)
				pairByPaste(t, h.shell.pairing)
				h.waitFor("failed", func() bool { return h.shell.pairing.stage == stageFailed })
			})
			shoot(t, "3-thread", preview.Options{Paired: true}, func(h *harness) {
				tv := h.openFirst()
				h.backend.FailNextSend()
				h.shell.main.composer.entry.SetText("This one could not be sent")
				h.shell.main.composer.submit()
				h.waitFor("failed", func() bool { return lastMessage(tv).Status == domain.StatusFailed })
				_ = h.backend.Receive("conv-2", "Unread message from Sam")
				h.waitFor("unread", func() bool { return h.shell.main.list.items[0].ID == "conv-2" })
				test.Type(h.shell.main.composer.entry, "Draft reply")
			})
			shoot(t, "4-offline-banners", preview.Options{Paired: true}, func(h *harness) {
				tv := h.openFirst()
				h.backend.GoOffline()
				h.backend.SetBanners(view.BannerCacheMemoryOnly)
				h.waitFor("offline", func() bool { return h.shell.status.label.Text == statusOffline })
				h.shell.main.composer.entry.SetText("Queued while offline")
				h.shell.main.composer.submit()
				h.waitFor("queued", func() bool { return lastMessage(tv).Status == domain.StatusQueued })
			})
			shoot(t, "6-clear-cache-confirm", preview.Options{Paired: true}, func(h *harness) {
				tv := h.openFirst()
				h.backend.GoOffline()
				h.shell.main.composer.entry.SetText("Queued while offline")
				h.shell.main.composer.submit()
				h.waitFor("queued", func() bool { return lastMessage(tv).Status == domain.StatusQueued })
				h.shell.account.clearCache.Action()
			})
			shoot(t, "7-logout-offline", preview.Options{Paired: true, PairingDelay: longPairing}, func(h *harness) {
				h.waitReady()
				h.backend.FailNextUnpair()
				h.shell.account.logout.Action()
				h.shell.confirmer.dialog.Confirm()
				h.waitFor("banners", func() bool { return h.shell.pairing != nil && len(h.shell.banners.root.Objects) == 2 })
			})
			shoot(t, "8-signed-out", preview.Options{Paired: true, PairingDelay: longPairing}, func(h *harness) {
				h.waitReady()
				h.backend.GaiaLoggedOut()
				h.waitFor("notice", func() bool { return h.shell.pairing != nil && !h.shell.pairing.notice.Hidden })
			})
			shoot(t, "9-error", preview.Options{Paired: true}, func(h *harness) {
				h.openFirst()
				h.backend.FailConnection()
				h.waitFor("error", func() bool { return !h.shell.status.retry.Hidden })
			})
			shoot(t, "10-unconfirmed", preview.Options{Paired: true}, func(h *harness) {
				tv := h.openFirst()
				h.backend.UnconfirmNextSend()
				h.shell.main.composer.entry.SetText("Sent while the connection dropped")
				h.shell.main.composer.submit()
				h.waitFor("unconfirmed", func() bool { return lastMessage(tv).Status == domain.StatusUnconfirmed })
			})
			shoot(t, "5-active-elsewhere", preview.Options{Paired: true}, func(h *harness) {
				h.openFirst()
				h.backend.SetState(domain.StateActiveElsewhere)
				h.waitFor("use here", func() bool { return !h.shell.status.useHere.Hidden })
			})
		})
	}
}

func writePNG(t *testing.T, path string, w fyne.Window) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, w.Canvas().Capture()); err != nil {
		t.Fatal(err)
	}
}

// pinnedExtras gives the preview enough conversations to pin six.
const pinnedExtras = 6

// TestPinnedScreenshots renders the #20 mock: 0, 1, 3, 4 and 6 pins.
func TestPinnedScreenshots(t *testing.T) {
	dir := os.Getenv(screenshotDirEnv)
	if dir == "" {
		t.Skip(screenshotDirEnv + " not set")
	}
	variants := map[string]fyne.ThemeVariant{"light": fynetheme.VariantLight, "dark": fynetheme.VariantDark}
	for name, variant := range variants {
		for _, pins := range []int{0, 1, 3, 4, 6} {
			t.Run(name, func(t *testing.T) {
				h := newHarness(t, preview.Options{Paired: true, ExtraConversations: pinnedExtras, Pins: pins})
				fyne.CurrentApp().Settings().SetTheme(variantTheme{mntheme.New(), variant})
				h.waitFor("the list and pins", func() bool {
					return h.shell.main != nil && len(h.shell.main.pinned.pins) == pins &&
						len(h.shell.main.list.items)+pins == 3+pinnedExtras
				})
				if pins > 0 {
					h.shell.main.pinned.cells[0].Tapped(nil)
				} else {
					h.shell.main.list.list.Select(0)
				}
				tv := h.shell.main.thread
				h.waitFor("thread", func() bool { return firstMessageIndex(tv.items) >= 0 })
				h.queue.drain()
				h.window.Content().Refresh()
				writePNG(t, filepath.Join(dir, fmt.Sprintf("pins-%d-%s.png", pins, name)), h.window)
			})
		}
	}
}

// TestPhotoScreenshots renders #21: six pins with generated photos (and
// initials for the group and the "no photo" pins), with the list switch
// off (release) and on (the T5 benchmark build).
func TestPhotoScreenshots(t *testing.T) {
	dir := os.Getenv(screenshotDirEnv)
	if dir == "" {
		t.Skip(screenshotDirEnv + " not set")
	}
	variants := map[string]fyne.ThemeVariant{"light": fynetheme.VariantLight, "dark": fynetheme.VariantDark}
	for name, variant := range variants {
		for _, inList := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				h := photoHarness(t, 0)
				fyne.CurrentApp().Settings().SetTheme(variantTheme{mntheme.New(), variant})
				l := h.shell.main.list
				l.photos = inList
				l.list.Refresh()
				header := h.shell.main.pinned
				h.waitFor("the photos", func() bool {
					for i, p := range header.pins {
						if h.backend.HasPhoto(p.ID) && !showsPhoto(header.cells[i].avatar) {
							return false
						}
					}
					ok := true
					forEachVisibleRow(l, func(r *conversationRow) {
						if inList && h.backend.HasPhoto(r.conv.ID) && !showsPhoto(r.avatar) {
							ok = false
						}
					})
					return ok
				})
				header.cells[0].Tapped(nil)
				tv := h.shell.main.thread
				h.waitFor("thread", func() bool { return firstMessageIndex(tv.items) >= 0 })
				h.queue.drain()
				h.window.Content().Refresh()
				list := "list-off"
				if inList {
					list = "list-on"
				}
				writePNG(t, filepath.Join(dir, fmt.Sprintf("photos-%s-%s.png", list, name)), h.window)
			})
		}
	}
}
