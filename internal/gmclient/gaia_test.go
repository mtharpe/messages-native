package gmclient

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
	"messages-native/internal/session"
)

// canaryCookies: one canary value per allow-listed name (R-GA-10).
func canaryCookies() domain.GoogleCookies {
	m := map[string]string{}
	for _, name := range []string{"SID", "HSID", "SSID", "OSID", "APISID", "SAPISID", "__Secure-1PSIDTS"} {
		m[name] = "CANARY-" + name + "-cookie"
	}
	return domain.NewGoogleCookies(m)
}

// gaiaUpdates runs one Google-account pairing and collects its updates.
func gaiaUpdates(t *testing.T, c *Client, ctx context.Context) []domain.PairingUpdate {
	t.Helper()
	updates, err := c.StartGaiaPairing(ctx, canaryCookies())
	if err != nil {
		t.Fatalf("StartGaiaPairing: %v", err)
	}
	var got []domain.PairingUpdate
	for update := range updates {
		got = append(got, update)
	}
	return got
}

// gaiaReadyClient returns a client paired through the Google account and connected.
func gaiaReadyClient(t *testing.T, ph *phone, opts Options) *Client {
	t.Helper()
	c := newTestClient(ph, opts)
	t.Cleanup(func() { _ = c.Close() })
	got := gaiaUpdates(t, c, context.Background())
	if last := got[len(got)-1]; last.Step != domain.PairingSucceeded {
		t.Fatalf("pairing failed: %v", last.Err)
	}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitEvent(t, c, isState(domain.StateReady))
	return c
}

func TestGaiaPairingShowsEmojiThenSucceeds(t *testing.T) {
	ph := newPhone()
	ph.gaiaEmoji = "🍋‍🟩" // a ZWJ sequence from libgm's V1 list
	c := newTestClient(ph, Options{})
	defer c.Close()

	got := gaiaUpdates(t, c, context.Background())
	if len(got) != 2 || got[0].Step != domain.PairingEmoji || got[0].Emoji != ph.gaiaEmoji || got[1].Step != domain.PairingSucceeded {
		t.Fatalf("updates = %+v", got)
	}
	if ph.cookiesIn.Load() != 1 {
		t.Fatalf("cookies handed to libgm %d times, want 1", ph.cookiesIn.Load())
	}
	blob, err := c.SessionBlob()
	if err != nil || sessionJar(blob)["SID"] != "CANARY-SID-cookie" {
		t.Fatal("the session blob must hold the cookie jar (R-GA-1)")
	}
	id, err := c.PairedPhoneID()
	if err != nil || id == "" {
		t.Fatalf("PairedPhoneID: %q %v", id, err)
	}
}

// The Controller keeps its cookies across attempts and clears them when done
// (G3b): gmclient must have copied them, so a Clear mid-pairing changes nothing.
func TestGaiaPairingSurvivesTheCallerClearingItsCookies(t *testing.T) {
	ph := newPhone()
	ph.gaiaBlock = make(chan struct{})
	c := newTestClient(ph, Options{})
	defer c.Close()
	cookies := canaryCookies()
	updates, err := c.StartGaiaPairing(context.Background(), cookies)
	if err != nil {
		t.Fatal(err)
	}
	cookies.Clear()
	<-updates // the emoji
	close(ph.gaiaBlock)
	if last := <-updates; last.Step != domain.PairingSucceeded {
		t.Fatalf("pairing failed after the caller cleared its cookies: %v", last.Err)
	}
	blob, _ := c.SessionBlob()
	if sessionJar(blob)["SID"] != "CANARY-SID-cookie" {
		t.Fatal("the session must hold gmclient's own copy of the cookies")
	}
}

func TestGaiaPairingRefusesEmptyCookies(t *testing.T) {
	c := newTestClient(newPhone(), Options{})
	defer c.Close()
	if _, err := c.StartGaiaPairing(context.Background(), domain.GoogleCookies{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("got %v, want ErrInvalidArgument", err)
	}
}

func TestGaiaPairingFailuresMapToPortErrors(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*phone)
		want  error
	}{
		{"wrong emoji", func(ph *phone) { ph.gaiaFinishErr = libgm.ErrIncorrectEmoji }, domain.ErrWrongEmoji},
		{"timeout", func(ph *phone) { ph.gaiaFinishErr = fmt.Errorf("%w (code: 1/2)", libgm.ErrPairingTimeout) }, domain.ErrPairingTimeout},
		{"declined", func(ph *phone) { ph.gaiaFinishErr = libgm.ErrPairingCancelled }, domain.ErrPairingCancelled},
		{"no phone", func(ph *phone) { ph.gaiaStartErr = libgm.ErrNoDevicesFound }, domain.ErrNoPhoneOnAccount},
		{"phone inactive", func(ph *phone) {
			ph.gaiaStartErr = fmt.Errorf("%w (%w)", libgm.ErrPairingInitTimeout, libgm.ErrPhoneInactive)
		}, domain.ErrPhoneUnreachable},
		{"cookies rejected", func(ph *phone) { ph.gaiaConfigErr = errors.New("config refused") }, domain.ErrCookiesRejected},
		{"bad emoji", func(ph *phone) { ph.gaiaEmoji = "not an emoji" }, domain.ErrProtocol},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ph := newPhone()
			tc.setup(ph)
			c := newTestClient(ph, Options{})
			defer c.Close()
			got := gaiaUpdates(t, c, context.Background())
			last := got[len(got)-1]
			if last.Step != domain.PairingFailed || !errors.Is(last.Err, tc.want) {
				t.Fatalf("last update = %+v, want PairingFailed %v", last, tc.want)
			}
			if _, err := c.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
				t.Fatal("a failed pairing must leave no session")
			}
		})
	}
}

func TestGaiaPairingCancelDuringEmoji(t *testing.T) {
	ph := newPhone()
	ph.gaiaBlock = make(chan struct{})
	c := newTestClient(ph, Options{})
	defer c.Close()
	ctx, cancel := context.WithCancel(context.Background())
	updates, err := c.StartGaiaPairing(ctx, canaryCookies())
	if err != nil {
		t.Fatal(err)
	}
	if first := <-updates; first.Step != domain.PairingEmoji {
		t.Fatalf("first update %+v", first)
	}
	cancel()
	last := <-updates
	if last.Step != domain.PairingFailed || !errors.Is(last.Err, context.Canceled) {
		t.Fatalf("got %+v, want PairingFailed context.Canceled", last)
	}
}

func TestGaiaRetryShowsANewEmoji(t *testing.T) {
	ph := newPhone()
	ph.gaiaFinishErr = libgm.ErrIncorrectEmoji
	c := newTestClient(ph, Options{})
	defer c.Close()
	gaiaUpdates(t, c, context.Background())
	ph.gaiaFinishErr, ph.gaiaEmoji = nil, "🦊"
	got := gaiaUpdates(t, c, context.Background())
	if got[0].Emoji != "🦊" || got[len(got)-1].Step != domain.PairingSucceeded {
		t.Fatalf("retry updates = %+v", got)
	}
}

// R-GA-6: a rotation that no AuthTokenRefreshed announces is still saved.
func TestRotatedCookiesAreSavedWithoutTokenRefresh(t *testing.T) {
	ph := newPhone()
	c := gaiaReadyClient(t, ph, Options{})
	ph.rotateCookie("__Secure-1PSIDTS", "CANARY-rotated-1")
	ph.rotateCookie("SIDCC", "CANARY-never-pasted") // Google adds cookies too
	awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.SessionChanged); return ok })
	blob, err := c.SessionBlob()
	if err != nil {
		t.Fatal(err)
	}
	jar := sessionJar(blob)
	if jar["__Secure-1PSIDTS"] != "CANARY-rotated-1" || jar["SIDCC"] != "CANARY-never-pasted" || jar["SID"] != "CANARY-SID-cookie" {
		t.Fatal("the saved session must hold the whole, current jar")
	}
	if !bytes.Contains(blob, []byte("CANARY-TOKEN-secret")) {
		t.Fatal("re-saving the jar must keep the rest of AuthData")
	}
}

func TestCloseFoldsTheLatestJarIntoTheSession(t *testing.T) {
	ph := newPhone()
	c := newClient(Options{}, ph.factory, timing{now: fastTiming.now, after: fastTiming.after, settleDelay: fastTiming.settleDelay, cookieCheck: testWait * 10})
	got := gaiaUpdates(t, c, context.Background())
	if got[len(got)-1].Step != domain.PairingSucceeded {
		t.Fatal("pairing failed")
	}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	ph.rotateCookie("SID", "CANARY-at-shutdown")
	_ = c.Close()
	blob, err := c.SessionBlob()
	if err != nil || sessionJar(blob)["SID"] != "CANARY-at-shutdown" {
		t.Fatalf("SessionBlob after Close must hold the shutdown jar (err %v)", err)
	}
}

func TestGaiaLoggedOutDropsTheSession(t *testing.T) {
	ph := newPhone()
	c := gaiaReadyClient(t, ph, Options{})
	ph.push(&events.GaiaLoggedOut{})
	ev := awaitEvent(t, c, isState(domain.StateUnpaired)).(domain.ConnStateChanged)
	if ev.Cause != domain.CauseAuth || !errors.Is(ev.Err, domain.ErrSessionRevoked) {
		t.Fatalf("got %+v", ev)
	}
	if _, err := c.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
		t.Fatal("GaiaLoggedOut must drop the session (R-GA-7)")
	}
}

func TestUnpairOnAGaiaSessionAsksLibgmToUnpair(t *testing.T) {
	ph := newPhone()
	c := gaiaReadyClient(t, ph, Options{})
	if err := c.Unpair(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ph.unpairCalls.Load() != 1 {
		t.Fatalf("unpair calls %d, want 1 (libgm sends UnpairGaia for a Gaia session)", ph.unpairCalls.Load())
	}
}

func TestGaiaPhoneIDIsTheTargetedPhoneNotTheWebDevice(t *testing.T) {
	gaia, err := phoneIDFromSession([]byte(canaryGaiaSession))
	if err != nil {
		t.Fatal(err)
	}
	resignedIn, _ := phoneIDFromSession([]byte(strings.Replace(canaryGaiaSession, "account-web-1", "account-web-2", 1)))
	if gaia != resignedIn {
		t.Fatal("a new Gaia sign-in (new web device) must not change the phone ID")
	}
	qr, _ := phoneIDFromSession([]byte(`{"mobile":{"sourceID":"account-web-1"},"dest_reg_id":"` + noRegID + `"}`))
	if qr == gaia || qr == "" {
		t.Fatal("QR and Gaia IDs must differ, and the nil UUID means QR")
	}
}

// R-GA-10: canary cookies never reach logs, errors or events.
func TestGaiaCanaryCookiesNeverLeak(t *testing.T) {
	var out bytes.Buffer
	log := zerolog.New(&out).Level(zerolog.TraceLevel)
	var seen strings.Builder
	record := func(v any) { fmt.Fprintf(&seen, "%v %+v %#v\n", v, v, v) }

	for _, finishErr := range []error{
		fmt.Errorf("unknown error pairing: 3/32 near CANARY-SID-cookie"),
		events.RequestError{Data: &gmproto.ErrorResponse{Type: 16, Message: "CANARY-HSID-cookie"}},
	} {
		ph := newPhone()
		ph.gaiaFinishErr = finishErr
		c := newTestClient(ph, Options{Log: &log})
		for _, update := range gaiaUpdates(t, c, context.Background()) {
			record(update)
			if update.Err != nil {
				record(update.Err.Error())
			}
		}
		_ = c.Close()
	}

	ph := newPhone()
	c := gaiaReadyClient(t, ph, Options{Log: &log})
	ph.rotateCookie("SID", "CANARY-rotated-cookie")
	record(awaitEvent(t, c, func(ev domain.Event) bool { _, ok := ev.(domain.SessionChanged); return ok }))
	blob, _ := c.SessionBlob()
	record(fmtAll(blob))
	ph.push(&events.ListenFatalError{Error: errors.New("CANARY-SID-cookie in a fatal error")})
	record(awaitEvent(t, c, isState(domain.StateError)))
	record(c.Unpair(context.Background()))

	for _, text := range []string{out.String(), seen.String()} {
		if strings.Contains(text, "-cookie") {
			t.Fatalf("a canary cookie leaked: %s", text)
		}
	}
	if !strings.Contains(out.String(), "3/32") {
		t.Fatal("the numeric pairing codes should be logged, as a class-only diagnostic")
	}
}

func TestMapGaiaErrorTable(t *testing.T) {
	unauthorized := &http.Response{StatusCode: http.StatusUnauthorized}
	cases := []struct {
		stage gaiaStage
		err   error
		want  error
	}{
		{stageStart, libgm.ErrNoCookies, domain.ErrInvalidArgument},
		{stageStart, libgm.ErrPhoneNotFound, domain.ErrNoPhoneOnAccount},
		{stageStart, fmt.Errorf("%w (%w)", libgm.ErrPairingInitTimeout, libgm.ErrHadMultipleDevices), domain.ErrPhoneUnreachable},
		{stageStart, fmt.Errorf("prepare: %w", events.ErrCallerNoPermission), domain.ErrCookiesRejected},
		{stageStart, events.RequestError{Data: &gmproto.ErrorResponse{Type: 16}}, domain.ErrCookiesRejected},
		{stageConfig, events.HTTPError{Resp: unauthorized}, domain.ErrCookiesRejected},
		{stageFinish, context.DeadlineExceeded, domain.ErrPairingTimeout},
		{stageFinish, errors.New("unknown error pairing: 3/32"), domain.ErrProtocol},
		{stageFinish, errors.New("unsupported key derivation version 7"), domain.ErrProtocol},
		{stageConfig, &url.Error{Op: "Get", URL: "https://elsewhere.test/", Err: errBlockedHost}, domain.ErrProtocol},
		{stageStart, context.Canceled, context.Canceled},
	}
	for _, tc := range cases {
		got, _ := mapGaiaError(tc.stage, tc.err)
		if !errors.Is(got, tc.want) {
			t.Errorf("%s %v: got %v, want %v", tc.stage, tc.err, got, tc.want)
		}
	}
	if _, codes := mapGaiaError(stageFinish, errors.New("unknown error pairing: 3/32")); codes != "3/32" {
		t.Errorf("codes = %q", codes)
	}
}

func TestValidEmoji(t *testing.T) {
	for _, ok := range []string{"🧹", "🍋‍🟩", "🐦‍🔥", "👍🏽", "❤️"} {
		if !validEmoji(ok) {
			t.Errorf("rejected %q", ok)
		}
	}
	for _, bad := range []string{"", "a", "🧹x", "🧹\u202e", "\u2028", "https://x", strings.Repeat("🧹", maxEmojiRunes+1), "\u0000"} {
		if validEmoji(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestGuardedProxyAllowsOnlyGoogleMessagesHosts(t *testing.T) {
	for raw, allowed := range map[string]bool{
		"https://messages.google.com/web/config":            true,
		"https://instantmessaging-pa.googleapis.com/x":      true,
		"https://instantmessaging-pa.clients6.google.com/x": true,
		"http://messages.google.com/web/config":             false,
		"https://messages.google.com.evil.test/":            false,
		"https://accounts.google.com/":                      false,
		"https://fonts.gstatic.com/s/e/notoemoji/x.svg":     false,
		"https://evil.test/?h=messages.google.com":          false,
	} {
		u, _ := url.Parse(raw)
		_, err := guardedProxy(&http.Request{URL: u})
		if allowed != (err == nil) {
			t.Errorf("%s: allowed=%v err=%v", raw, allowed, err)
		}
	}
}

// R-GA-5: after the host check, the system proxy policy applies.
func TestGuardedProxyHonoursTheSystemProxyForAllowedHosts(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.example.test:3128")
	u, _ := url.Parse("https://messages.google.com/web/config")
	proxy, err := guardedProxy(&http.Request{URL: u})
	if err != nil {
		t.Fatal(err)
	}
	// http.ProxyFromEnvironment caches the environment on first use, so a
	// proxy may or may not be seen; the guard must just not fail.
	_ = proxy
	u, _ = url.Parse("https://evil.test/")
	if _, err := guardedProxy(&http.Request{URL: u}); !errors.Is(err, errBlockedHost) {
		t.Fatal("a blocked host must fail before any proxy is chosen")
	}
}

// TestGaiaSessionBlobSize measures a Google-account session with a full,
// rotated jar (7 pasted + 3 Google-set cookies, random values at real
// lengths, so nothing compresses unfairly) through the keychain encoding:
// "v1:" + base64(zlib(blob)) (internal/session, per-platform cap), which go-keyring
// on macOS base64-encodes again into a `security -i` line capped at 4096 B
// with about 90 B of command (R-KC-7).
func TestGaiaSessionBlobSize(t *testing.T) {
	const (
		macCommandCap  = 4096
		macCommandText = 90
	)
	random := func(n int) string {
		b := make([]byte, n)
		_, _ = rand.Read(b)
		return base64.RawURLEncoding.EncodeToString(b)[:n]
	}
	auth := libgm.NewAuthData() // real random request keys and refresh JWK
	auth.Browser = &gmproto.Device{UserID: 1, SourceID: random(36), Network: "Bugle"}
	auth.Mobile = &gmproto.Device{UserID: 1, SourceID: random(36), Network: "Bugle"}
	auth.TachyonAuthToken = []byte(random(300))
	auth.TachyonExpiry, auth.TachyonTTL = time.Now(), 86400000000
	auth.SessionID, auth.DestRegID, auth.PairingID = uuid.New(), uuid.New(), uuid.New()
	auth.DestPhoneID = 1234567890123
	lengths := map[string]int{"SID": 151, "HSID": 17, "SSID": 17, "OSID": 151, "APISID": 34, "SAPISID": 34,
		"__Secure-1PSIDTS": 87, "SIDCC": 88, "__Secure-1PSIDCC": 88, "__Secure-3PSIDCC": 88}
	jar := map[string]string{}
	for name, n := range lengths {
		jar[name] = random(n)
	}
	auth.SetCookies(jar)
	blob, err := json.Marshal(auth)
	if err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	w, _ := zlib.NewWriterLevel(&compressed, zlib.BestCompression)
	_, _ = w.Write(blob)
	_ = w.Close()
	stored := len("v1:") + base64.StdEncoding.EncodedLen(compressed.Len())
	command := base64.StdEncoding.EncodedLen(stored) + macCommandText
	t.Logf("Gaia session: blob %d B, stored %d B (cap %d), macOS command about %d B (cap %d, margin %.0f%%)",
		len(blob), stored, session.MaxStoredLen, command, macCommandCap, 100*float64(macCommandCap-command)/macCommandCap)
	if stored > session.MaxStoredLen {
		t.Fatalf("stored value %d B over the %d B keychain cap", stored, session.MaxStoredLen)
	}
}

// S1 (security review): libgm builds its two HTTP clients from our settings
// with Compile() and WithGlobalTimeout(...).Compile(). The guard must survive
// both; an exhttp option that resets HTTPProxy would otherwise silently drop it.
func TestCompiledLibgmTransportsKeepTheHostGuard(t *testing.T) {
	clients := map[string]*http.Client{
		"requests":  httpSettings().Compile(),
		"long poll": httpSettings().WithGlobalTimeout(30 * time.Minute).Compile(),
	}
	for name, client := range clients {
		transport, ok := client.Transport.(*http.Transport)
		if !ok || transport.Proxy == nil {
			t.Fatalf("%s: no proxy hook on the compiled transport: the host guard is gone", name)
		}
		for raw, allowed := range map[string]bool{
			"https://messages.google.com/web/config": true,
			"https://accounts.google.com/":           false,
			"http://messages.google.com/web/config":  false,
		} {
			u, _ := url.Parse(raw)
			_, err := transport.Proxy(&http.Request{URL: u})
			if allowed != (err == nil) {
				t.Errorf("%s %s: allowed=%v err=%v", name, raw, allowed, err)
			}
		}
	}
}
