package gmclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"messages-native/internal/domain"
)

// R-CO-1: building a client touches neither libgm nor the network.
func TestNoNetworkBeforePairingOrConnect(t *testing.T) {
	ph := newPhone()
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	if _, err := c.SessionBlob(); err != nil {
		t.Fatalf("SessionBlob: %v", err)
	}
	if ph.factoryCalls.Load() != 0 || ph.networkCalls.Load() != 0 {
		t.Fatalf("New made %d libgm clients and %d network calls", ph.factoryCalls.Load(), ph.networkCalls.Load())
	}
}

func TestRestoredSessionConnects(t *testing.T) {
	ph := newPhone()
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if got := string(ph.lastSessionIn.Load().([]byte)); got != canaryToken {
		t.Fatal("Connect did not use the restored session")
	}
}

func TestCorruptSessionIsReported(t *testing.T) {
	for name, factory := range map[string]protocolFactory{"fake": newPhone().factory, "libgm": newLibgmProtocol} {
		t.Run(name, func(t *testing.T) {
			c := newClient(Options{Session: domain.SessionData("CANARY-TOKEN-{not json")}, factory, fastTiming)
			defer c.Close()
			err := c.Connect(context.Background())
			if !errors.Is(err, domain.ErrSessionCorrupt) || containsCanary(err.Error()) {
				t.Fatalf("Connect with a corrupt session: %v", err)
			}
		})
	}
}

func TestConnectRejectedCredentialsDropsSession(t *testing.T) {
	ph := newPhone()
	ph.connectErr = events.ErrInvalidCredentials
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	if err := c.Connect(context.Background()); !errors.Is(err, domain.ErrSessionRevoked) {
		t.Fatalf("Connect: %v", err)
	}
	if _, err := c.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
		t.Fatal("rejected session kept")
	}
}

func TestConnectTransientErrorKeepsSession(t *testing.T) {
	ph := newPhone()
	ph.connectErr = errors.New("CANARY-BODY-dial failed")
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	err := c.Connect(context.Background())
	if !errors.Is(err, domain.ErrProtocol) || containsCanary(err.Error()) {
		t.Fatalf("Connect: %v", err)
	}
	if _, err := c.SessionBlob(); err != nil {
		t.Fatal("transient error dropped the session (R-KC-3)")
	}
}

// Connect right after pairing waits settleDelay (else the phone unpairs us).
func TestConnectWaitsAfterPairing(t *testing.T) {
	ph := newPhone()
	var waited time.Duration
	tm := fastTiming
	tm.settleDelay = time.Hour
	tm.after = func(d time.Duration) <-chan time.Time {
		if d > time.Minute {
			waited = d
			return time.After(0)
		}
		return time.After(d)
	}
	c := newClient(Options{}, ph.factory, tm)
	defer c.Close()
	updates, _ := c.StartPairing(context.Background())
	for range updates {
	}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if waited < 59*time.Minute {
		t.Fatalf("Connect waited %s, want about settleDelay", waited)
	}
}

func TestPairingRefreshesThenTimesOut(t *testing.T) {
	ph := newPhone()
	ph.pairOnLogin = false
	c := newTestClient(ph, Options{})
	defer c.Close()
	updates, err := c.StartPairing(context.Background())
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	qrs := 0
	var last domain.PairingUpdate
	for update := range updates {
		if update.Step == domain.PairingQR {
			qrs++
		}
		last = update
	}
	if qrs != qrAttempts || ph.refreshes.Load() != qrAttempts-1 {
		t.Fatalf("%d QR codes, %d refreshes; want %d and %d", qrs, ph.refreshes.Load(), qrAttempts, qrAttempts-1)
	}
	if last.Step != domain.PairingFailed || !errors.Is(last.Err, context.DeadlineExceeded) {
		t.Fatalf("final update: %+v", last)
	}
	awaitEvent(t, c, isState(domain.StateUnpaired))
}

func TestPairingCancel(t *testing.T) {
	ph := newPhone()
	ph.pairOnLogin = false
	c := newTestClient(ph, Options{})
	defer c.Close()
	ctx, cancel := context.WithCancel(context.Background())
	updates, _ := c.StartPairing(ctx)
	<-updates
	cancel()
	var last domain.PairingUpdate
	for update := range updates {
		last = update
	}
	if last.Step != domain.PairingFailed || !errors.Is(last.Err, context.Canceled) {
		t.Fatalf("after cancel: %+v", last)
	}
	if _, err := c.StartPairing(context.Background()); err != nil {
		t.Fatalf("pairing again after a cancel: %v", err)
	}
}

func TestCloseDuringPairing(t *testing.T) {
	ph := newPhone()
	ph.pairOnLogin = false
	c := newTestClient(ph, Options{})
	updates, _ := c.StartPairing(context.Background())
	<-updates
	done := make(chan struct{})
	go func() { _ = c.Close(); close(done) }()
	var last domain.PairingUpdate
	for update := range updates {
		last = update
	}
	<-done
	if !errors.Is(last.Err, domain.ErrClosed) {
		t.Fatalf("after Close: %+v", last)
	}
}

func TestUnpairIsBestEffort(t *testing.T) {
	ph := newPhone()
	ph.unpairErr = errBoom
	c := readyClient(t, ph)
	if err := c.Unpair(context.Background()); err == nil {
		t.Fatal("the remote error must be reported, so the app can tell the user")
	}
	if _, err := c.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
		t.Fatal("the local session must be dropped even when the remote unpair fails")
	}
}

func TestUnpairWithoutConnectionUsesSavedSession(t *testing.T) {
	ph := newPhone()
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	if err := c.Unpair(context.Background()); err != nil {
		t.Fatalf("Unpair: %v", err)
	}
	if ph.networkCalls.Load() != 1 {
		t.Fatalf("want exactly the remote unpair call, got %d network calls", ph.networkCalls.Load())
	}
}

func TestWatchdogEscalates(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	_ = c
	ph.push(&events.NoDataReceived{})
	eventually(t, func() bool { return ph.setActive.Load() == 1 })
	ph.push(&events.NoDataReceived{})
	eventually(t, func() bool { return ph.reconnects.Load() == 1 })
}

// M2 and L3: Unpair abandons a pairing run; a late scan restores nothing,
// and the phone is not asked to unpair a client that never paired.
func TestUnpairDuringPairingAbandonsRun(t *testing.T) {
	ph := newPhone()
	ph.pairOnLogin = false
	c := newTestClient(ph, Options{})
	defer c.Close()
	updates, err := c.StartPairing(context.Background())
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	<-updates
	ph.mu.Lock()
	pairingHandler := ph.handlers[0]
	ph.mu.Unlock()

	if err := c.Unpair(context.Background()); err != nil {
		t.Fatalf("Unpair during pairing: %v", err)
	}
	pairingHandler(pairedSignal{}) // the phone scans too late
	var last domain.PairingUpdate
	for update := range updates {
		last = update
	}
	if last.Step != domain.PairingFailed || !errors.Is(last.Err, context.Canceled) {
		t.Fatalf("abandoned run ended with %+v", last)
	}
	if _, err := c.SessionBlob(); !errors.Is(err, domain.ErrNotPaired) {
		t.Fatal("a late scan restored a session after Unpair")
	}
	if ph.unpairCalls.Load() != 0 {
		t.Fatal("asked the phone to unpair a client that never paired")
	}
	if _, err := c.StartPairing(context.Background()); err != nil {
		t.Fatalf("pairing again right after Unpair: %v", err)
	}
}

// L2: a hanging handshake is bounded by the caller's ctx, and its attempt
// is cancelled so no long poll starts later.
func TestConnectHonoursCallerContext(t *testing.T) {
	ph := newPhone()
	ph.connectBlock = make(chan struct{})
	c := newTestClient(ph, Options{Session: domain.SessionData(canaryToken)})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := c.Connect(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Connect: %v", err)
	}
	if _, err := c.ListConversations(context.Background(), 1); !errors.Is(err, domain.ErrNotConnected) {
		t.Fatal("an abandoned handshake left the client connected")
	}
	close(ph.connectBlock)
	ph.connectBlock = nil
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect after a timed-out attempt: %v", err)
	}
}
