package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

// longPairing keeps the fake QR up for the whole test.
const longPairing = time.Hour

// fakeQRMarker is part of the fake pairing URL; it must never be drawn as text.
const fakeQRMarker = "support.google.com"

func TestPairingWaitsForConsent(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()

	pv := h.shell.pairing
	if pv == nil || h.shell.main != nil {
		t.Fatal("first launch without cache must show the pairing screen")
	}
	if pv.stage != stageConsent {
		t.Fatalf("stage = %v, want consent", pv.stage)
	}
	if n := h.backend.pairingCalls.Load(); n != 0 {
		t.Fatalf("StartPairing called %d times before consent (R-CO-1)", n)
	}
	body := strings.Join(visibleTexts(h.window), "\n")
	for _, must := range []string{"Google's servers", "metadata", "Connect"} {
		if !strings.Contains(body, must) {
			t.Errorf("consent text lacks %q", must)
		}
	}

	test.Tap(pv.connect)
	h.waitFor("the QR", func() bool { return pv.stage == stageShowingQR && pv.qr.Image != nil })
	if n := h.backend.pairingCalls.Load(); n != 1 {
		t.Fatalf("StartPairing calls = %d, want 1", n)
	}
}

func TestQRIsNeverText(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()
	test.Tap(h.shell.pairing.connect)
	h.waitFor("the QR", func() bool { return h.shell.pairing.qr.Image != nil })
	for _, s := range visibleTexts(h.window) {
		if strings.Contains(s, fakeQRMarker) {
			t.Fatalf("QR URL drawn as text: %q (R-QR-1)", s)
		}
	}
}

func TestCancelDropsQR(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()
	pv := h.shell.pairing
	test.Tap(pv.connect)
	h.waitFor("the QR", func() bool { return pv.qr.Image != nil })

	test.Tap(pv.cancel)
	if pv.qr.Image != nil {
		t.Fatal("QR kept after Cancel (R-QR-2)")
	}
	if pv.stage != stageConsent {
		t.Fatalf("stage = %v, want consent", pv.stage)
	}
	ctx := *h.backend.lastCtx.Load()
	h.waitFor("pairing context cancelled", func() bool { return ctx.Err() != nil })
}

func TestWindowCloseDropsQR(t *testing.T) {
	h := newHarness(t, preview.Options{PairingDelay: longPairing})
	h.queue.drain()
	pv := h.shell.pairing
	test.Tap(pv.connect)
	h.waitFor("the QR", func() bool { return pv.qr.Image != nil })

	h.shell.close()
	if pv.qr.Image != nil {
		t.Fatal("QR kept after window close (R-QR-2)")
	}
	ctx := *h.backend.lastCtx.Load()
	h.waitFor("pairing context cancelled", func() bool { return ctx.Err() != nil })
}

func TestPairingSuccessOpensList(t *testing.T) {
	h := newHarness(t, preview.Options{})
	h.queue.drain()
	pv := h.shell.pairing
	test.Tap(pv.connect)
	h.waitReady()
	if h.shell.pairing != nil {
		t.Fatal("pairing screen still shown after success")
	}
	if pv.qr.Image != nil {
		t.Fatal("QR kept after success (R-QR-2)")
	}
}

func TestCachedSessionOpensOnList(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.queue.drain()
	if h.shell.pairing != nil || h.shell.main == nil {
		t.Fatal("a paired launch must open on the list, not the pairing screen")
	}
	if n := h.backend.pairingCalls.Load(); n != 0 {
		t.Fatalf("StartPairing called %d times on a paired launch", n)
	}
}

func TestUnpairReturnsToPairing(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.SetState(domain.StateUnpaired)
	h.waitFor("the pairing screen", func() bool { return h.shell.pairing != nil })
	if h.shell.main != nil {
		t.Fatal("views of the wiped session kept")
	}
}

func TestLogoutReturnsToPairing(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.Logout()
	h.waitFor("the pairing screen", func() bool { return h.shell.pairing != nil && h.shell.main == nil })
	if h.backend.pairingCalls.Load() != 0 {
		t.Fatal("logout must not start pairing: consent is asked again (R-CO-2)")
	}
}

func TestClearCacheKeepsSession(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.ClearCache()
	h.waitFor("the list rebuilt", func() bool { return h.shell.main != nil && len(h.shell.main.list.items) > 0 })
	if h.shell.pairing != nil {
		t.Fatal("clearing the cache must not unpair")
	}
}
