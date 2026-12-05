package messengertest

import (
	"context"
	"errors"
	"testing"

	"messages-native/internal/domain"
)

// factory builds a fresh, unpaired Messenger.
type factory = func(t *testing.T) domain.Messenger

// Run is the contract every domain.Messenger must pass. newMessenger returns a
// fresh, unpaired instance for each subtest; the suite closes it.
//
// Against a live backend, pass Live() and SendTo(<test thread>): the suite
// pairs once per subtest (a QR to scan) and really sends to that thread.
// Use a throwaway phone (build tag integration, GM_LIVE=1).
func Run(t *testing.T, newMessenger factory, opts ...Option) {
	t.Helper()
	cfg := newConfig(opts)
	cases := []struct {
		name string
		test func(*testing.T, factory, config)
	}{
		{"RequiresPairing", testRequiresPairing},
		{"PairingEmitsSessionChanged", testPairingEmitsSessionChanged},
		{"ConnectReachesReady", testConnectReachesReady},
		{"PairedPhoneIDStable", testPairedPhoneIDStable},
		{"ListConversations", testListConversations},
		{"FetchMessages", testFetchMessages},
		{"FetchMessagesPaging", testFetchMessagesPaging},
		{"SendTextValidation", testSendTextValidation},
		{"SendTextStatusProgression", testSendTextStatusProgression},
		{"UseHereWhenReady", testUseHereWhenReady},
		{"CancelledContext", testCancelledContext},
		{"Unpair", testUnpair},
		{"GaiaPairingToReady", testGaiaPairingToReady},
		{"GaiaPairingNeedsCookies", testGaiaPairingNeedsCookies},
		{"GaiaFailures", testGaiaFailures},
		{"GaiaLoggedOut", testGaiaLoggedOut},
		{"ThumbnailsNeedConnection", testThumbnailsNeedConnection},
		{"ThumbnailsRequestLimits", testThumbnailsRequestLimits},
		{"ThumbnailsTrustOnlyTheRequest", testThumbnailsTrustOnlyTheRequest},
		{"PausedIsDisconnected", testPausedIsDisconnected},
		{"UseHereTakesOver", testUseHereTakesOver},
		{"Close", testClose},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { tc.test(t, newMessenger, cfg) })
	}
}

func expectErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: got error %v, want %v", what, err, want)
	}
}

func testRequiresPairing(t *testing.T, newMessenger factory, _ config) {
	m := fresh(t, newMessenger)
	ctx := testContext(t, EventTimeout)
	expectErr(t, "Connect before pairing", m.Connect(ctx), domain.ErrNotPaired)
	_, err := m.SessionBlob()
	expectErr(t, "SessionBlob before pairing", err, domain.ErrNotPaired)
	_, err = m.PairedPhoneID()
	expectErr(t, "PairedPhoneID before pairing", err, domain.ErrNotPaired)
	_, err = m.ListConversations(ctx, conversationLimit)
	expectErr(t, "ListConversations before connect", err, domain.ErrNotConnected)
	err = m.SendText(ctx, "any", domain.NewTmpID(), "hello")
	expectErr(t, "SendText before connect", err, domain.ErrNotConnected)
}

func testPairingEmitsSessionChanged(t *testing.T, newMessenger factory, _ config) {
	m := fresh(t, newMessenger)
	pair(t, m)
	awaitEvent(t, m, isSessionChanged)
	blob, err := m.SessionBlob()
	if err != nil || len(blob) == 0 {
		t.Fatalf("SessionBlob after pairing: %d bytes, err %v", len(blob), err)
	}
}

// testPairedPhoneIDStable: the ID exists after pairing, is the same after
// Connect (which refreshes the token on a real backend), is not the session
// blob, and is gone after Unpair.
func testPairedPhoneIDStable(t *testing.T, newMessenger factory, _ config) {
	m := fresh(t, newMessenger)
	pair(t, m)
	paired, err := m.PairedPhoneID()
	if err != nil || paired == "" {
		t.Fatalf("PairedPhoneID after pairing: %q, %v", paired, err)
	}
	blob, _ := m.SessionBlob()
	if paired == string(blob) {
		t.Fatal("PairedPhoneID must not be the session blob")
	}
	if err := m.Connect(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitState(t, m, domain.StateReady)
	if connected, _ := m.PairedPhoneID(); connected != paired {
		t.Fatal("PairedPhoneID changed across Connect")
	}
	if err := m.Unpair(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Unpair: %v", err)
	}
	_, err = m.PairedPhoneID()
	expectErr(t, "PairedPhoneID after Unpair", err, domain.ErrNotPaired)
}

func testConnectReachesReady(t *testing.T, newMessenger factory, _ config) {
	pairAndConnect(t, newMessenger)
}

func testUseHereWhenReady(t *testing.T, newMessenger factory, _ config) {
	m := pairAndConnect(t, newMessenger)
	if err := m.UseHere(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("UseHere while Ready: %v", err)
	}
}

func testCancelledContext(t *testing.T, newMessenger factory, _ config) {
	m := pairAndConnect(t, newMessenger)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := m.ListConversations(ctx, conversationLimit)
	expectErr(t, "ListConversations with cancelled ctx", err, context.Canceled)
	err = m.SendText(ctx, "any", domain.NewTmpID(), "hello")
	expectErr(t, "SendText with cancelled ctx", err, context.Canceled)
}

func testUnpair(t *testing.T, newMessenger factory, _ config) {
	m := pairAndConnect(t, newMessenger)
	if err := m.Unpair(testContext(t, EventTimeout)); err != nil {
		t.Fatalf("Unpair: %v", err)
	}
	awaitState(t, m, domain.StateUnpaired)
	_, err := m.SessionBlob()
	expectErr(t, "SessionBlob after Unpair", err, domain.ErrNotPaired)
	_, err = m.ListConversations(testContext(t, EventTimeout), conversationLimit)
	expectErr(t, "ListConversations after Unpair", err, domain.ErrNotConnected)
}

func testClose(t *testing.T, newMessenger factory, _ config) {
	m := fresh(t, newMessenger)
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	for range m.Events() { //nolint:revive // drain until closed
	}
	ctx := testContext(t, EventTimeout)
	expectErr(t, "Connect after Close", m.Connect(ctx), domain.ErrClosed)
	_, err := m.StartPairing(ctx)
	expectErr(t, "StartPairing after Close", err, domain.ErrClosed)
	cookies := domain.NewGoogleCookies(map[string]string{"SID": "CANARY-SID-closed"})
	_, err = m.StartGaiaPairing(ctx, cookies)
	expectErr(t, "StartGaiaPairing after Close", err, domain.ErrClosed)
}
