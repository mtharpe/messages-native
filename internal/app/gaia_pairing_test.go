package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
)

// Fake values only (R-GA-10): every value carries the canary.
var gaiaFake = map[string]string{
	"SID": "CANARY-SID-1", "HSID": "CANARY-HSID-2", "SSID": "CANARY-SSID-3", "OSID": "CANARY-OSID-4",
	"APISID": "CANARY-APISID-5", "SAPISID": "CANARY-SAPISID-6", "__Secure-1PSIDTS": "CANARY-PSIDTS-7",
}

func gaiaPaste() []byte {
	parts := []string{"NID=CANARY-NID-dropped"}
	for _, name := range config.GaiaCookieNames() {
		parts = append(parts, name+"="+gaiaFake[name])
	}
	return []byte("curl 'https://messages.google.com/web/config' -H 'Cookie: " + strings.Join(parts, "; ") + "'")
}

// slowPairing makes the fake hold each emoji until the context ends.
func slowPairing(h *harness) {
	h.newSpy = func(paired bool) *spyMessenger {
		return &spyMessenger{Messenger: fake.New(fake.Options{Paired: paired, PairingDelay: time.Hour})}
	}
}

// drain reads an attempt to its end.
func drain(t *testing.T, updates <-chan view.GaiaUpdate) []view.GaiaUpdate {
	t.Helper()
	var got []view.GaiaUpdate
	timeout := time.After(eventuallyTimeout)
	for {
		select {
		case u, ok := <-updates:
			if !ok {
				return got
			}
			got = append(got, u)
		case <-timeout:
			t.Fatal("the pairing channel did not close")
		}
	}
}

func next(t *testing.T, updates <-chan view.GaiaUpdate) view.GaiaUpdate {
	t.Helper()
	select {
	case u, ok := <-updates:
		if !ok {
			t.Fatal("the pairing channel closed early")
		}
		return u
	case <-time.After(eventuallyTimeout):
		t.Fatal("no pairing update")
	}
	return view.GaiaUpdate{}
}

func heldCookies(c *Controller) (int, int) {
	c.gaia.mu.Lock()
	defer c.gaia.mu.Unlock()
	return c.gaia.cookies.Len(), c.gaia.left
}

func TestGaiaPairingParsesZeroesHandsOverAndPairs(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	paste := gaiaPaste()
	info, updates, err := c.StartGaiaPairing(context.Background(), paste)
	must(t, err)
	if strings.Trim(string(paste), "\x00") != "" {
		t.Fatal("the paste was not zeroed")
	}
	if info.Found != 7 || info.Total != 7 || len(info.Missing) != 0 {
		t.Fatalf("info = %+v", info)
	}
	got := drain(t, updates)
	if len(got) != 2 || got[0].Step != domain.PairingEmoji || got[0].Emoji == "" || got[1].Step != domain.PairingSucceeded {
		t.Fatalf("updates = %+v", got)
	}
	if d := time.Until(got[0].Deadline); d < config.GaiaConfirmTimeout-time.Minute || d > config.GaiaConfirmTimeout {
		t.Fatalf("deadline %v away", d)
	}
	calls := h.spy.gaiaCalls()
	if len(calls) != 1 || len(calls[0]) != 7 || calls[0]["SID"] != gaiaFake["SID"] || calls[0]["NID"] != "" {
		t.Fatalf("handed over %d cookie sets", len(calls))
	}
	eventually(t, "paired, connected and saved", func() bool {
		saves, _ := h.secrets.counts()
		return c.Status().Paired && c.Status().State == domain.StateReady && saves > 0
	})
	if n, left := heldCookies(c); n != 0 || left != 0 {
		t.Fatalf("cookies still held after success: %d, %d attempts", n, left)
	}
	if _, err := c.RetryGaiaPairing(context.Background()); !errors.Is(err, view.ErrNoPairingAttempt) {
		t.Fatalf("retry after success: %v", err)
	}
}

func TestGaiaPairingMissingCookiesStartsNothing(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	paste := []byte("curl 'x' -b 'SID=CANARY-1; HSID=CANARY-2'")
	info, updates, err := c.StartGaiaPairing(context.Background(), paste)
	if !errors.Is(err, view.ErrCookiesMissing) || updates != nil {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(info.Missing, ",") != "SSID,OSID,APISID,SAPISID" || info.Found != 2 || info.Total != 7 {
		t.Fatalf("info = %+v", info)
	}
	if strings.Trim(string(paste), "\x00") != "" {
		t.Fatal("the paste was not zeroed")
	}
	if len(h.spy.gaiaCalls()) != 0 {
		t.Fatal("pairing started without the required cookies")
	}
	if n, _ := heldCookies(c); n != 0 {
		t.Fatal("cookies held after a refused paste")
	}
}

func TestGaiaPairingBadPasteIsZeroedAndRefused(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	for text, want := range map[string]error{
		"   ":              view.ErrPasteEmpty,
		"CANARY just text": view.ErrPasteNoCookieHeader,
		`{"SID": CANARY}`:  view.ErrPasteNotJSONObject,
		strings.Repeat("x", config.GaiaMaxPasteBytes+1): view.ErrPasteTooLarge,
	} {
		paste := []byte(text)
		_, updates, err := c.StartGaiaPairing(context.Background(), paste)
		if !errors.Is(err, want) || updates != nil {
			t.Fatalf("err = %v, want %v", err, want)
		}
		if strings.Contains(err.Error(), "CANARY") {
			t.Fatal("the error quotes the paste")
		}
		if strings.Trim(string(paste), "\x00") != "" {
			t.Fatal("a refused paste was not zeroed")
		}
	}
	if len(h.spy.gaiaCalls()) != 0 {
		t.Fatal("a bad paste reached the Messenger")
	}
}

func TestGaiaPairingRetryBudget(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.spy.FailNextGaiaPairing(domain.ErrWrongEmoji)
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	emojis := map[string]bool{}
	for i, fail := range []error{domain.ErrPairingTimeout, domain.ErrWrongEmoji, nil} {
		got := drain(t, updates)
		emojis[got[0].Emoji] = true
		last := got[len(got)-1]
		if last.Step != domain.PairingFailed || last.AttemptsLeft != config.GaiaPairAttempts-1-i {
			t.Fatalf("attempt %d: %+v", i+1, last)
		}
		if fail == nil {
			break
		}
		h.spy.FailNextGaiaPairing(fail)
		updates, err = c.RetryGaiaPairing(context.Background())
		must(t, err)
	}
	if len(emojis) != config.GaiaPairAttempts {
		t.Fatalf("%d different emojis over %d attempts", len(emojis), config.GaiaPairAttempts)
	}
	if _, err := c.RetryGaiaPairing(context.Background()); !errors.Is(err, view.ErrNoPairingAttempt) {
		t.Fatalf("a 4th attempt: %v", err)
	}
	if n, _ := heldCookies(c); n != 0 {
		t.Fatal("cookies held after the last attempt")
	}
	if len(h.spy.gaiaCalls()) != config.GaiaPairAttempts {
		t.Fatalf("%d Messenger calls", len(h.spy.gaiaCalls()))
	}
}

func TestGaiaPairingFailuresThatEndThePaste(t *testing.T) {
	for _, fail := range []error{domain.ErrCookiesRejected, domain.ErrPairingCancelled, domain.ErrInvalidArgument} {
		t.Run(fail.Error(), func(t *testing.T) {
			h := newHarness(t)
			c := h.start()
			h.spy.FailNextGaiaPairing(fail)
			_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
			must(t, err)
			got := drain(t, updates)
			last := got[len(got)-1]
			if !errors.Is(last.Err, fail) || last.AttemptsLeft != 0 {
				t.Fatalf("last = %+v", last)
			}
			if _, err := c.RetryGaiaPairing(context.Background()); !errors.Is(err, view.ErrNoPairingAttempt) {
				t.Fatalf("retry: %v", err)
			}
		})
	}
}

func TestGaiaPairingCancelDropsTheCookies(t *testing.T) {
	cancels := map[string]func(*Controller, context.CancelFunc){
		"ctx":    func(_ *Controller, cancel context.CancelFunc) { cancel() },
		"Cancel": func(c *Controller, _ context.CancelFunc) { c.CancelGaiaPairing() },
	}
	for name, stop := range cancels {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			slowPairing(h)
			c := h.start()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, updates, err := c.StartGaiaPairing(ctx, gaiaPaste())
			must(t, err)
			if u := next(t, updates); u.Step != domain.PairingEmoji {
				t.Fatalf("first update %+v", u)
			}
			stop(c, cancel)
			got := drain(t, updates)
			if len(got) != 1 || !errors.Is(got[0].Err, context.Canceled) || got[0].AttemptsLeft != 0 {
				t.Fatalf("after cancel: %+v", got)
			}
			if n, _ := heldCookies(c); n != 0 {
				t.Fatal("cookies held after cancel")
			}
			if _, err := c.RetryGaiaPairing(context.Background()); !errors.Is(err, view.ErrNoPairingAttempt) {
				t.Fatalf("retry after cancel: %v", err)
			}
		})
	}
}

// A new paste replaces the pairing in progress; the old attempt's end must not
// drop the new paste's cookies or spend its attempts.
func TestGaiaPairingNewPasteReplacesTheOldOne(t *testing.T) {
	h := newHarness(t)
	slowPairing(h)
	c := h.start()
	_, first, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	next(t, first)
	_, second, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	if got := drain(t, first); len(got) != 1 || !errors.Is(got[0].Err, context.Canceled) {
		t.Fatalf("old attempt: %+v", got)
	}
	next(t, second)
	if n, left := heldCookies(c); n != 7 || left != config.GaiaPairAttempts-1 {
		t.Fatalf("new paste lost its cookies: %d held, %d left", n, left)
	}
	c.CancelGaiaPairing()
	drain(t, second)
}

func TestGaiaLateSuccessAfterCancelDoesNotPair(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	c.gaia.mu.Lock()
	oldGen := c.gaia.gen
	c.gaia.mu.Unlock()
	c.CancelGaiaPairing()
	if update, ok := c.gaiaStep(context.Background(), oldGen, 0, domain.PairingUpdate{Step: domain.PairingSucceeded}); ok {
		t.Fatalf("stale success was delivered: %+v", update)
	}
	if c.Status().Paired || h.spy.connects.Load() != 0 {
		t.Fatal("late success paired or connected after Cancel")
	}
}

func TestGaiaLateSuccessAfterContextCancelDoesNotPair(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	ctx, cancel := context.WithCancel(context.Background())
	c.gaia.mu.Lock()
	gen := c.gaia.gen
	c.gaia.mu.Unlock()
	cancel()
	if update, ok := c.gaiaStep(ctx, gen, 0, domain.PairingUpdate{Step: domain.PairingSucceeded}); ok {
		t.Fatalf("cancelled success was delivered: %+v", update)
	}
	if c.Status().Paired || h.spy.connects.Load() != 0 {
		t.Fatal("late success paired or connected after context cancellation")
	}
}

func TestGaiaLateSuccessAfterReplacementPasteDoesNotPair(t *testing.T) {
	h := newHarness(t)
	slowPairing(h)
	c := h.start()
	_, first, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	next(t, first)
	c.gaia.mu.Lock()
	oldGen := c.gaia.gen
	c.gaia.mu.Unlock()
	_, second, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	if update, ok := c.gaiaStep(context.Background(), oldGen, 0, domain.PairingUpdate{Step: domain.PairingSucceeded}); ok {
		t.Fatalf("replaced attempt delivered stale success: %+v", update)
	}
	if c.Status().Paired || h.spy.connects.Load() != 0 {
		t.Fatal("replaced attempt paired or connected")
	}
	c.CancelGaiaPairing()
	drain(t, first)
	drain(t, second)
}

func TestGaiaSuccessListenerCanCancelPairing(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	var blocked atomic.Bool
	var once sync.Once
	c.Subscribe(func(change view.Change) {
		if change.Kind != view.StatusChanged || !c.Status().Paired {
			return
		}
		once.Do(func() {
			done := make(chan struct{})
			go func() { c.CancelGaiaPairing(); close(done) }()
			select {
			case <-done:
			case <-time.After(time.Second):
				blocked.Store(true)
			}
		})
	})
	c.gaia.mu.Lock()
	gen := c.gaia.gen
	c.gaia.mu.Unlock()
	if _, ok := c.gaiaStep(context.Background(), gen, 0, domain.PairingUpdate{Step: domain.PairingSucceeded}); !ok {
		t.Fatal("current success was dropped")
	}
	if blocked.Load() {
		t.Fatal("success notification held gaia.mu while a listener cancelled pairing")
	}
}

func TestGaiaPairingErrorsAreClassesOnly(t *testing.T) {
	cases := map[error]error{
		fmt.Errorf("%w: https://messages.google.com/?c=CANARY-x", domain.ErrPhoneUnreachable): domain.ErrPhoneUnreachable,
		errors.New("unknown pairing error CANARY-y"):                                          domain.ErrProtocol,
		fmt.Errorf("finish: %w", context.DeadlineExceeded):                                    context.DeadlineExceeded,
	}
	for fail, want := range cases {
		h := newHarness(t)
		c := h.start()
		h.spy.FailNextGaiaPairing(fail)
		_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
		must(t, err)
		got := drain(t, updates)
		last := got[len(got)-1]
		if last.Err != want {
			t.Fatalf("Err = %v, want exactly %v", last.Err, want)
		}
		if strings.Contains(fmt.Sprintf("%+v", got), "CANARY") {
			t.Fatal("an update carries text from below")
		}
		if last.AttemptsLeft != config.GaiaPairAttempts-1 {
			t.Fatalf("a %v failure should keep the cookies: %d left", want, last.AttemptsLeft)
		}
	}
}

// R-GA-10: no canary in any update, paste summary, error or status, on success
// and failure paths.
func TestGaiaPairingNeverExposesCookieValues(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	var seen []string
	h.spy.FailNextGaiaPairing(domain.ErrWrongEmoji)
	info, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	seen = append(seen, fmt.Sprintf("%+v %#v", info, info))
	for _, u := range drain(t, updates) {
		seen = append(seen, fmt.Sprintf("%+v %#v", u, u))
	}
	updates, err = c.RetryGaiaPairing(context.Background())
	must(t, err)
	for _, u := range drain(t, updates) {
		seen = append(seen, fmt.Sprintf("%+v %#v", u, u))
	}
	eventually(t, "paired", func() bool { return c.Status().Paired })
	seen = append(seen, fmt.Sprintf("%+v", c.Status()))
	c.gaia.mu.Lock()
	seen = append(seen, fmt.Sprintf("%+v %#v", c.gaia.cookies, c.gaia.cookies))
	c.gaia.mu.Unlock()
	for _, s := range seen {
		if strings.Contains(s, "CANARY") {
			t.Fatalf("a cookie value reached the view: %d-char string", len(s))
		}
	}
}

func TestGaiaLoggedOutIsFatalAndWipes(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	h.spy.GaiaLoggedOut()
	eventually(t, "unpaired with CauseAuth, session deleted", func() bool {
		st := c.Status()
		_, deletes := h.secrets.counts()
		return !st.Paired && st.State == domain.StateUnpaired && st.Cause == domain.CauseAuth && deletes > 0 && h.secrets.saved() == nil
	})
	if c.Status().HasBanner(view.BannerLoggedOut) {
		t.Fatal("a server sign-out is not a logout: the cookies are already revoked")
	}
	if len(c.Conversations()) != 0 {
		t.Fatal("the window was not cleared")
	}
}

func TestLogoutSaysTheCookiesAreNotRevoked(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	c.Logout()
	eventually(t, "logged out with the not-revoked banner", func() bool {
		st := c.Status()
		return !st.Paired && st.HasBanner(view.BannerLoggedOut)
	})
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	drain(t, updates)
	eventually(t, "the banner cleared by the next pairing", func() bool {
		st := c.Status()
		return st.Paired && !st.HasBanner(view.BannerLoggedOut)
	})
}

// R-GA-6: Close folds the live cookie jar into the session, so the last save
// must come after it.
func TestCloseSavesTheSessionAfterTheMessengerCloses(t *testing.T) {
	h := newHarness(t)
	var afterClose atomic.Int32
	h.secrets.onSave = func() {
		if h.spy.closed.Load() {
			afterClose.Add(1)
		}
	}
	c := h.start()
	h.pair()
	must(t, c.Close())
	if afterClose.Load() == 0 {
		t.Fatal("no session save after the Messenger closed")
	}
}

func TestCloseDropsHeldCookies(t *testing.T) {
	h := newHarness(t)
	slowPairing(h)
	c := h.start()
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	next(t, updates)
	must(t, c.Close())
	drain(t, updates)
	if n, left := heldCookies(c); n != 0 || left != 0 {
		t.Fatalf("cookies held after Close: %d, %d", n, left)
	}
	if _, err := c.RetryGaiaPairing(context.Background()); !errors.Is(err, view.ErrNoPairingAttempt) {
		t.Fatalf("retry after Close: %v", err)
	}
}

// Review S1: Retry during a running attempt is refused and changes nothing;
// it must not cancel that attempt or drop the cookies.
func TestGaiaRetryWhileAnAttemptRunsIsRefused(t *testing.T) {
	h := newHarness(t)
	slowPairing(h)
	c := h.start()
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	next(t, updates)
	if _, err := c.RetryGaiaPairing(context.Background()); !errors.Is(err, view.ErrPairingInProgress) {
		t.Fatalf("retry during an attempt: %v", err)
	}
	if n, left := heldCookies(c); n != 7 || left != config.GaiaPairAttempts-1 {
		t.Fatalf("the refused retry changed the held cookies: %d held, %d left", n, left)
	}
	select {
	case u, ok := <-updates:
		t.Fatalf("the running attempt was disturbed: %+v, open=%v", u, ok)
	case <-time.After(50 * time.Millisecond):
	}
	if len(h.spy.gaiaCalls()) != 1 {
		t.Fatalf("%d Messenger calls", len(h.spy.gaiaCalls()))
	}
	c.CancelGaiaPairing()
	drain(t, updates)
}

// The flag clears before the failure goes out: "Try again" clicked on the
// Failed update itself is never refused, even while that worker is still
// finishing (held there by the seam).
func TestGaiaRetryRightOnTheFailureIsAccepted(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	release := make(chan struct{})
	var once sync.Once
	c.beforeGaiaEnd = func() { once.Do(func() { <-release }) }
	h.spy.FailNextGaiaPairing(domain.ErrWrongEmoji)
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	next(t, updates) // emoji
	if u := next(t, updates); u.Step != domain.PairingFailed {
		t.Fatalf("got %+v", u)
	}
	retry, err := c.RetryGaiaPairing(context.Background())
	close(release)
	if err != nil {
		t.Fatalf("retry on the failure, first worker still finishing: %v", err)
	}
	got := drain(t, retry)
	if last := got[len(got)-1]; last.Step != domain.PairingSucceeded {
		t.Fatalf("the retry did not run: %+v", got)
	}
	drain(t, updates)
}
