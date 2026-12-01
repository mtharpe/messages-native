package messengertest

import (
	"errors"
	"testing"

	"messages-native/internal/domain"
)

// GaiaControls is the optional test control of a backend that can stage
// Google-account pairing failures (internal/fake). The failure-path tests run
// only for backends that implement it; gmclient covers them in its own tests.
type GaiaControls interface {
	FailNextGaiaPairing(err error)
	GaiaLoggedOut()
}

// testCookies are fictional, canary-marked cookies (R-GA-10). A live run
// must pass real ones with GaiaCookies; the Gaia tests are skipped otherwise.
func testCookies(cfg config) (domain.GoogleCookies, bool) {
	if cfg.gaiaCookies != nil {
		return cfg.gaiaCookies(), true
	}
	if cfg.live {
		return domain.GoogleCookies{}, false
	}
	return domain.NewGoogleCookies(map[string]string{
		"SID": "CANARY-SID-test", "HSID": "CANARY-HSID-test", "SSID": "CANARY-SSID-test",
		"OSID": "CANARY-OSID-test", "APISID": "CANARY-APISID-test", "SAPISID": "CANARY-SAPISID-test",
	}), true
}

// gaiaPair runs StartGaiaPairing and returns its updates up to the result.
func gaiaPair(t *testing.T, m domain.Messenger, cfg config) []domain.PairingUpdate {
	t.Helper()
	cookies, ok := testCookies(cfg)
	if !ok {
		t.Skip("live backend without GaiaCookies")
	}
	updates, err := m.StartGaiaPairing(testContext(t, PairingTimeout), cookies)
	if err != nil {
		t.Fatalf("StartGaiaPairing: %v", err)
	}
	var got []domain.PairingUpdate
	for update := range updates {
		got = append(got, update)
	}
	if len(got) < 2 || got[0].Step != domain.PairingEmoji || got[0].Emoji == "" {
		t.Fatalf("Gaia pairing must start with one PairingEmoji, got %d updates", len(got))
	}
	for _, update := range got[1 : len(got)-1] {
		t.Fatalf("unexpected update between the emoji and the result: step %d", update.Step)
	}
	return got
}

func testGaiaPairingToReady(t *testing.T, newMessenger factory, cfg config) {
	m := fresh(t, newMessenger)
	got := gaiaPair(t, m, cfg)
	if last := got[len(got)-1]; last.Step != domain.PairingSucceeded {
		t.Fatalf("Gaia pairing failed: %v", last.Err)
	}
	awaitEvent(t, m, isSessionChanged)
	if id, err := m.PairedPhoneID(); err != nil || id == "" {
		t.Fatalf("PairedPhoneID after Gaia pairing: %q, %v", id, err)
	}
	if err := m.Connect(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitState(t, m, domain.StateReady)
	if err := m.Unpair(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Unpair: %v", err)
	}
	awaitState(t, m, domain.StateUnpaired)
	_, err := m.SessionBlob()
	expectErr(t, "SessionBlob after Unpair", err, domain.ErrNotPaired)
}

func testGaiaPairingNeedsCookies(t *testing.T, newMessenger factory, _ config) {
	m := fresh(t, newMessenger)
	_, err := m.StartGaiaPairing(testContext(t, EventTimeout), domain.GoogleCookies{})
	expectErr(t, "StartGaiaPairing without cookies", err, domain.ErrInvalidArgument)
}

// testGaiaFailures: wrong emoji, timeout and cookies rejected end the attempt
// with that error and leave no session; a retry then works with a new emoji.
func testGaiaFailures(t *testing.T, newMessenger factory, cfg config) {
	for _, want := range []error{domain.ErrWrongEmoji, domain.ErrPairingTimeout, domain.ErrCookiesRejected} {
		m := fresh(t, newMessenger)
		controls, ok := m.(GaiaControls)
		if !ok {
			t.Skip("backend has no Gaia test controls")
		}
		controls.FailNextGaiaPairing(want)
		first := gaiaPair(t, m, cfg)
		if last := first[len(first)-1]; last.Step != domain.PairingFailed || !errors.Is(last.Err, want) {
			t.Fatalf("got step %d err %v, want PairingFailed %v", last.Step, last.Err, want)
		}
		_, err := m.SessionBlob()
		expectErr(t, "SessionBlob after a failed Gaia pairing", err, domain.ErrNotPaired)
		retry := gaiaPair(t, m, cfg)
		if retry[0].Emoji == first[0].Emoji || retry[len(retry)-1].Step != domain.PairingSucceeded {
			t.Fatal("a retry must show a new emoji and may succeed")
		}
	}
}

// testGaiaLoggedOut: Google ending the account session drops the session,
// with CauseAuth and ErrSessionRevoked (R-GA-7).
func testGaiaLoggedOut(t *testing.T, newMessenger factory, cfg config) {
	m := fresh(t, newMessenger)
	controls, ok := m.(GaiaControls)
	if !ok {
		t.Skip("backend has no Gaia test controls")
	}
	gaiaPair(t, m, cfg)
	if err := m.Connect(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitState(t, m, domain.StateReady)
	controls.GaiaLoggedOut()
	changed := awaitEvent(t, m, func(ev domain.Event) bool {
		c, ok := ev.(domain.ConnStateChanged)
		return ok && c.State == domain.StateUnpaired
	}).(domain.ConnStateChanged)
	if changed.Cause != domain.CauseAuth || !errors.Is(changed.Err, domain.ErrSessionRevoked) {
		t.Fatalf("GaiaLoggedOut: cause %v err %v, want CauseAuth ErrSessionRevoked", changed.Cause, changed.Err)
	}
	_, err := m.SessionBlob()
	expectErr(t, "SessionBlob after GaiaLoggedOut", err, domain.ErrNotPaired)
}
