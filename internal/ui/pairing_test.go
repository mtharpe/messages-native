package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

// longPairing keeps the fake emoji up for the whole test.
const longPairing = time.Hour

// quickPairing ends a fake attempt soon (with success or a forced failure).
const quickPairing = 10 * time.Millisecond

// canaryMarker is in every canary cookie value; it must never be drawn.
const canaryMarker = "CANARY-COOKIE"

// canaryPaste is a multi-line "Copy as cURL" with a canary value for every
// allow-listed cookie (R-GA-10).
func canaryPaste(names []string) string {
	pairs := make([]string, len(names))
	for i, n := range names {
		pairs[i] = n + "=" + canaryMarker + "-" + n
	}
	return "curl 'https://messages.google.com/web/config' \\\n  -H 'Cookie: " +
		strings.Join(pairs, "; ") + "' \\\n  -H 'accept: */*'"
}

func pairingHarness(t *testing.T, opts preview.Options) (*harness, *pairingView) {
	t.Helper()
	h := newHarness(t, opts)
	h.queue.drain()
	if h.shell.pairing == nil {
		t.Fatal("no pairing screen")
	}
	return h, h.shell.pairing
}

// assertNoCanary fails when a canary cookie value is in any text of the
// window, shown or hidden.
func assertNoCanary(t *testing.T, h *harness) {
	t.Helper()
	for _, s := range visibleTexts(h.window) {
		if strings.Contains(s, canaryMarker) {
			t.Fatalf("a cookie value is in the UI: %q", s)
		}
	}
}

func TestPairingWaitsForConsent(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	if pv.stage != stageConsent || !pv.paste.Hidden {
		t.Fatalf("stage %v: the paste field must stay hidden until consent (R-GA-4)", pv.stage)
	}
	body := strings.Join(visibleTexts(h.window), "\n")
	for _, must := range []string{"whole Google account", "does not revoke", "Your devices", "private browser window", "metadata"} {
		if !strings.Contains(body, must) {
			t.Errorf("consent text lacks %q", must)
		}
	}
	test.Tap(pv.accept)
	if pv.stage != stagePaste || !pv.connect.Disabled() {
		t.Fatal("after consent: the paste screen, with Connect disabled until something is pasted")
	}
	if n := h.backend.pairingCalls.Load(); n != 0 {
		t.Fatalf("pairing called %d times before Connect (R-CO-1)", n)
	}
	pairByPaste(t, pv)
	h.waitFor("the emoji", func() bool { return pv.stage == stageEmoji })
	if n := h.backend.pairingCalls.Load(); n != 1 {
		t.Fatalf("pairing calls = %d, want 1", n)
	}
	if h.backend.qrCalls.Load() != 0 {
		t.Fatal("the QR path was used (ADR §14.6)")
	}
}

func TestPasteFieldIsMaskedWithoutCopy(t *testing.T) {
	_, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pasteInto(t, pv, preview.SampleCookiePaste)
	if !pv.entry.Password {
		t.Fatal("the paste field is not masked (R-GA-3)")
	}
	if pv.entry.ActionItem == nil || pv.entry.ActionItem.Visible() {
		t.Fatal("the paste field offers a show-password button")
	}
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent("")
	pv.entry.TypedShortcut(&fyne.ShortcutSelectAll{})
	pv.entry.TypedShortcut(&fyne.ShortcutCopy{Clipboard: clip})
	pv.entry.TypedShortcut(&fyne.ShortcutCut{Clipboard: clip})
	if clip.Content() != "" || pv.entry.Text == "" {
		t.Fatal("Copy or Cut took the paste out of the field")
	}
}

func TestConnectEmptiesFieldUndoAndClipboard(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	if !strings.Contains(preview.SampleCookiePaste, "\n") {
		t.Fatal("the sample paste must be multi-line, as browsers copy it")
	}
	pairByPaste(t, pv)
	if pv.entry.Text != "" {
		t.Fatal("the paste field is not empty after Connect")
	}
	pv.entry.TypedShortcut(&fyne.ShortcutUndo{})
	if pv.entry.Text != "" {
		t.Fatal("Undo brought the paste back (F13)")
	}
	if got := fyne.CurrentApp().Clipboard().Content(); got != "" {
		t.Fatal("the clipboard still holds the paste")
	}
	// The multi-line paste survived the single-line field: all cookies read,
	// so the attempt reached the emoji.
	h.waitFor("the emoji", func() bool { return pv.stage == stageEmoji })
}

func TestNoCookieValueOnAnyScreen(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pasteInto(t, pv, canaryPaste(config.GaiaCookieNames()))
	test.Tap(pv.connect)
	h.waitFor("the emoji", func() bool { return pv.stage == stageEmoji })
	assertNoCanary(t, h)

	test.Tap(pv.cancel)
	pasteInto(t, pv, canaryPaste([]string{"SID", "HSID"}))
	test.Tap(pv.connect)
	h.waitFor("the missing names", func() bool { return pv.stage == stagePaste && pv.pasteResult.Text != "" })
	assertNoCanary(t, h)
}

func TestMissingCookiesAreNamedNotShown(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pasteInto(t, pv, canaryPaste([]string{"SID", "HSID"}))
	test.Tap(pv.connect)
	h.waitFor("the paste result", func() bool { return pv.pasteResult.Text != "" })
	got := pv.pasteResult.Text
	want := fmt.Sprintf("2 of %d cookies found. Missing: SSID, OSID, APISID, SAPISID", len(config.GaiaCookieNames()))
	if !strings.HasPrefix(got, want) {
		t.Fatalf("paste result %q, want it to start with %q", got, want)
	}
	if pv.entry.Text != "" {
		t.Fatal("the field kept a refused paste")
	}
}

func TestPasteProblemsShowAReason(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pasteInto(t, pv, "this is not a request")
	test.Tap(pv.connect)
	h.waitFor("the reason", func() bool { return pv.pasteResult.Text != "" })
	if pv.pasteResult.Text != pasteNoCookieText || pv.stage != stagePaste {
		t.Fatalf("stage %v, reason %q", pv.stage, pv.pasteResult.Text)
	}
}

func TestEmojiIsDrawnLargeWithCountdown(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pairByPaste(t, pv)
	h.waitFor("the emoji", func() bool { return pv.stage == stageEmoji })
	if !pv.emoji.image.Visible() || pv.emoji.image.Image == nil {
		t.Fatalf("emoji %q not drawn from the bundled pictures", pv.emoji.shown)
	}
	if s := pv.emoji.image.MinSize(); s.Width < pairingEmojiSize {
		t.Fatalf("emoji drawn %v wide, want about %d", s.Width, pairingEmojiSize)
	}
	if pv.countdown.Hidden || pv.countdown.Text != countdownText(config.GaiaConfirmTimeout) {
		t.Fatalf("countdown %q", pv.countdown.Text)
	}
	if pv.cancel.Hidden {
		t.Fatal("no Cancel while the emoji is shown")
	}
}

func TestCountdownText(t *testing.T) {
	for left, want := range map[time.Duration]string{
		3 * time.Minute:         "Time left: 3:00",
		61*time.Second + 400e6:  "Time left: 1:01",
		9 * time.Second:         "Time left: 0:09",
		-5 * time.Second:        "Time left: 0:00",
		179*time.Second + 600e6: "Time left: 3:00",
	} {
		if got := countdownText(left); got != want {
			t.Errorf("countdownText(%v) = %q, want %q", left, got, want)
		}
	}
}

func TestCancelDuringEmojiDropsEverything(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pairByPaste(t, pv)
	h.waitFor("the emoji", func() bool { return pv.stage == stageEmoji })
	ctx := *h.backend.lastCtx.Load()
	test.Tap(pv.cancel)
	if pv.stage != stagePaste || pv.emoji.shown != "" || pv.emoji.image.Image != nil {
		t.Fatal("Cancel must drop the emoji and go back to the paste screen (R-GA-9)")
	}
	if h.backend.cancels.Load() == 0 {
		t.Fatal("Cancel did not drop the held cookies")
	}
	h.waitFor("the attempt cancelled", func() bool { return ctx.Err() != nil })
	if _, err := h.backend.RetryGaiaPairing(context.Background()); err == nil {
		t.Fatal("cookies still held after Cancel")
	}
}

func TestWindowCloseDropsPasteAndEmoji(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pairByPaste(t, pv)
	h.waitFor("the emoji", func() bool { return pv.stage == stageEmoji })
	ctx := *h.backend.lastCtx.Load()
	h.shell.close()
	if pv.emoji.shown != "" || pv.emoji.image.Image != nil || pv.entry.Text != "" || pv.ticker != nil {
		t.Fatal("emoji, paste or countdown kept after window close")
	}
	h.waitFor("the attempt cancelled", func() bool { return ctx.Err() != nil })
}

func TestWrongEmojiOffersTryAgain(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: quickPairing})
	h.backend.FailNextGaiaPairing(domain.ErrWrongEmoji)
	pairByPaste(t, pv)
	h.waitFor("the failure", func() bool { return pv.stage == stageFailed })
	if !strings.HasPrefix(pv.message.Text, failWrongEmoji) || !strings.Contains(pv.message.Text, attemptsText(config.GaiaPairAttempts-1)) {
		t.Fatalf("message %q", pv.message.Text)
	}
	if pv.tryAgain.Hidden || pv.emoji.shown != "" {
		t.Fatal("a wrong emoji must offer Try again, and drop the emoji")
	}
	test.Tap(pv.tryAgain)
	h.waitReady()
	if h.shell.pairing != nil {
		t.Fatal("still on the pairing screen after a successful retry")
	}
}

func TestRejectedCookiesAskForANewPaste(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: quickPairing})
	h.backend.FailNextGaiaPairing(domain.ErrCookiesRejected)
	pairByPaste(t, pv)
	h.waitFor("the failure", func() bool { return pv.stage == stageFailed })
	if !strings.HasPrefix(pv.message.Text, failCookiesRefused) {
		t.Fatalf("message %q", pv.message.Text)
	}
	if !pv.tryAgain.Hidden || pv.repaste.Hidden {
		t.Fatal("rejected cookies cannot be retried: Paste again only")
	}
	test.Tap(pv.repaste)
	if pv.stage != stagePaste {
		t.Fatalf("stage %v after Paste again", pv.stage)
	}
}

func TestPasteAgainDropsTheHeldSignIn(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: quickPairing})
	h.backend.FailNextGaiaPairing(domain.ErrPairingTimeout)
	pairByPaste(t, pv)
	h.waitFor("the failure", func() bool { return pv.stage == stageFailed })
	if pv.tryAgain.Hidden || pv.repaste.Hidden {
		t.Fatal("a timeout offers both Try again and Paste again")
	}
	test.Tap(pv.repaste)
	if _, err := h.backend.RetryGaiaPairing(context.Background()); err == nil {
		t.Fatal("Paste again kept the held cookies")
	}
}

// A FetchConfig timeout is a raw context.DeadlineExceeded: the network, not
// the user cancelling.
func TestTimeoutIsANetworkError(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{PairingDelay: quickPairing})
	h.backend.FailNextGaiaPairing(context.DeadlineExceeded)
	pairByPaste(t, pv)
	h.waitFor("the failure", func() bool { return pv.stage == stageFailed })
	if !strings.HasPrefix(pv.message.Text, failNetwork) {
		t.Fatalf("a timeout shows %q, want the network reason", pv.message.Text)
	}
}

func TestFailureReasons(t *testing.T) {
	wrap := func(err error) error { return fmt.Errorf("attempt 2: %w", err) }
	for err, want := range map[error]string{
		domain.ErrWrongEmoji:           failWrongEmoji,
		domain.ErrPairingTimeout:       failTimedOut,
		domain.ErrCookiesRejected:      failCookiesRefused,
		domain.ErrPhoneUnreachable:     failPhoneAway,
		domain.ErrNoPhoneOnAccount:     failNoPhone,
		domain.ErrPairingCancelled:     failDeclined,
		context.DeadlineExceeded:       failNetwork,
		wrap(context.DeadlineExceeded): failNetwork,
		domain.ErrNotConnected:         failNetwork,
		domain.ErrProtocol:             failUnknown,
		wrap(domain.ErrWrongEmoji):     failWrongEmoji,
		view.ErrNoPairingAttempt:       attemptsUsedUp,
	} {
		if got := failureText(err); got != want {
			t.Errorf("failureText(%v) = %q, want %q", err, got, want)
		}
	}
	if !userCancelled(context.Canceled) || userCancelled(context.DeadlineExceeded) {
		t.Fatal("only a cancel is the user's own; a deadline is a failure")
	}
}

func TestPairingSuccessOpensList(t *testing.T) {
	h, pv := pairingHarness(t, preview.Options{})
	pairByPaste(t, pv)
	h.waitReady()
	if h.shell.pairing != nil {
		t.Fatal("pairing screen still shown after success")
	}
	if pv.emoji.shown != "" || pv.entry.Text != "" {
		t.Fatal("emoji or paste kept after success")
	}
}

func TestBackFromPasteWipesIt(t *testing.T) {
	_, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pasteInto(t, pv, preview.SampleCookiePaste)
	pv.leaveToConsent()
	if pv.stage != stageConsent || pv.entry.Text != "" {
		t.Fatal("Back must wipe the paste")
	}
	if fyne.CurrentApp().Clipboard().Content() != "" {
		t.Fatal("Back left the paste in the clipboard")
	}
	pv.entry.TypedShortcut(&fyne.ShortcutUndo{})
	if pv.entry.Text != "" {
		t.Fatal("Undo brought the paste back after Back")
	}
}

func TestCloseClearsAPastedClipboardOnly(t *testing.T) {
	_, pv := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent("unrelated")
	pv.Close() // nothing pasted: the clipboard is not ours
	if clip.Content() != "unrelated" {
		t.Fatal("an empty field cleared an unrelated clipboard")
	}
	h2, pv2 := pairingHarness(t, preview.Options{PairingDelay: longPairing})
	pasteInto(t, pv2, preview.SampleCookiePaste)
	h2.shell.close()
	if clip.Content() != "" || pv2.entry.Text != "" {
		t.Fatal("closing with a paste in the field left it in the clipboard")
	}
}

func TestPairingEmojiValidation(t *testing.T) {
	for e, want := range map[string]bool{
		"🦊": true, "🍋‍🟩": true, "❤": true, "❤️": true, "☎": true,
		"": false, "a": false, "<b>": false, "🦊 x": false,
		strings.Repeat("🦊", maxPairingEmojiRunes+1): false,
		"\xff": false,
	} {
		if got := validPairingEmoji(e); got != want {
			t.Errorf("validPairingEmoji(%q) = %v, want %v", e, got, want)
		}
	}
}

func TestCachedSessionOpensOnList(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.queue.drain()
	if h.shell.pairing != nil || h.shell.main == nil {
		t.Fatal("a paired launch must open on the list, not the pairing screen")
	}
	if n := h.backend.pairingCalls.Load(); n != 0 {
		t.Fatalf("pairing called %d times on a paired launch", n)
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

func TestLogoutShowsHowToRevoke(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.FailNextUnpair()
	h.backend.Logout()
	h.waitFor("the pairing screen", func() bool { return h.shell.pairing != nil && h.shell.main == nil })
	h.waitFor("both banners", func() bool { return len(h.shell.banners.root.Objects) == 2 })
	texts := strings.Join(visibleTexts(h.window), "\n")
	for _, must := range []string{view.GaiaLoggedOutText, view.GaiaUnpairFailedText} {
		if !strings.Contains(texts, must) {
			t.Fatalf("after logout the screen lacks %q (R-GA-8)", must)
		}
	}
	if h.backend.pairingCalls.Load() != 0 {
		t.Fatal("logout must not start pairing: consent is asked again (R-CO-2)")
	}
	if h.shell.pairing.stage != stageConsent {
		t.Fatal("after logout the consent screen comes first")
	}
}

func TestGoogleEndedSessionNotice(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.backend.GaiaLoggedOut()
	h.waitFor("the pairing screen", func() bool { return h.shell.pairing != nil })
	h.waitFor("the notice", func() bool { return !h.shell.pairing.notice.Hidden })
	if h.shell.pairing.notice.Text != view.GaiaSessionEndedText {
		t.Fatalf("notice %q", h.shell.pairing.notice.Text)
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
