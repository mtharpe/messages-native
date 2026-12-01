package gmclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/util"

	"messages-native/internal/domain"
)

func alert(kind gmproto.AlertType) *gmproto.UserAlertEvent {
	return &gmproto.UserAlertEvent{AlertType: kind}
}

func isPaused(cause domain.ConnCause) func(domain.Event) bool {
	return func(ev domain.Event) bool {
		changed, ok := ev.(domain.ConnStateChanged)
		return ok && changed.State == domain.StateActiveElsewhere && changed.Cause == cause
	}
}

// displacedClient returns a ready client that another device just displaced.
func displacedClient(t *testing.T, ph *phone) *Client {
	t.Helper()
	c := readyClient(t, ph)
	ph.push(alert(gmproto.AlertType_BROWSER_INACTIVE))
	awaitEvent(t, c, isPaused(domain.CauseDisplaced))
	return c
}

func TestBrowserInactivePausesDisconnectedKeepingTheSession(t *testing.T) {
	ph := newPhone()
	c := displacedClient(t, ph)
	if _, err := c.SessionBlob(); err != nil {
		t.Fatalf("a displaced client must keep its session: %v", err)
	}
	if _, err := c.ListConversations(context.Background(), 10); !errors.Is(err, domain.ErrNotConnected) {
		t.Fatalf("a paused client is disconnected, got %v", err)
	}
	if err := c.Connect(context.Background()); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("Connect while paused must be refused (R-MM-3), got %v", err)
	}
}

// R-MM-3: while paused nothing claims the session or reconnects by itself.
func TestPausedClientNeverTakesTheSessionBack(t *testing.T) {
	ph := newPhone()
	c := displacedClient(t, ph)
	factory, network, active, reconnects := ph.factoryCalls.Load(), ph.networkCalls.Load(), ph.setActive.Load(), ph.reconnects.Load()

	ph.push(&events.ListenTemporaryError{Error: errBoom}) // a network blip
	ph.push(&events.NoDataReceived{})                     // the receive watchdog
	ph.push(&events.PingFailed{Error: errBoom, ErrorCount: 3})
	ph.push(alert(gmproto.AlertType_BROWSER_INACTIVE_FROM_TIMEOUT))
	c.watchdog.stalled() // a watchdog tick fired directly
	_ = c.Connect(context.Background())
	ph.rotateCookie("SIDCC", "rotated-while-paused") // the jar watcher must be gone
	time.Sleep(100 * time.Millisecond)               // 20 cookie-check intervals

	for drained := false; !drained; {
		select {
		case ev := <-c.Events():
			if _, saved := ev.(domain.SessionChanged); saved {
				t.Fatal("a paused client saved the cookie jar (R-MM-3: no cookie save)")
			}
		default:
			drained = true
		}
	}

	if ph.factoryCalls.Load() != factory || ph.networkCalls.Load() != network ||
		ph.setActive.Load() != active || ph.reconnects.Load() != reconnects {
		t.Fatalf("a paused client touched the network: factory %d→%d network %d→%d setActive %d→%d reconnect %d→%d",
			factory, ph.factoryCalls.Load(), network, ph.networkCalls.Load(), active, ph.setActive.Load(), reconnects, ph.reconnects.Load())
	}
}

func TestTimeoutAndInactivityAlertsReArmWithoutPausing(t *testing.T) {
	for _, kind := range []gmproto.AlertType{
		gmproto.AlertType_BROWSER_INACTIVE_FROM_TIMEOUT, gmproto.AlertType_BROWSER_INACTIVE_FROM_INACTIVITY,
	} {
		t.Run(kind.String(), func(t *testing.T) {
			ph := newPhone()
			c := readyClient(t, ph)
			ph.push(alert(kind))
			eventually(t, func() bool { return ph.setActive.Load() == 1 })
			if _, err := c.ListConversations(context.Background(), 10); err != nil {
				t.Fatalf("still connected after a %s alert, got %v", kind, err)
			}
			select {
			case ev := <-c.Events():
				if changed, ok := ev.(domain.ConnStateChanged); ok && changed.State == domain.StateActiveElsewhere {
					t.Fatalf("%s must not pause", kind)
				}
			default:
			}
		})
	}
}

func TestUseHereTakesOverAndThePhoneConfirms(t *testing.T) {
	for name, confirm := range map[string]any{
		"browser active": alert(gmproto.AlertType_BROWSER_ACTIVE),
		"first data":     &gmproto.Conversation{ConversationID: "conv-1", Name: "Alex Example", LastMessageTimestamp: fakeBaseMicro},
	} {
		t.Run(name, func(t *testing.T) {
			ph := newPhone()
			c := displacedClient(t, ph)
			factory := ph.factoryCalls.Load()
			if err := c.UseHere(context.Background()); err != nil {
				t.Fatalf("UseHere: %v", err)
			}
			awaitEvent(t, c, isState(domain.StateTakingOver))
			if ph.factoryCalls.Load() != factory+1 {
				t.Fatal("a take-over must connect (libgm's postConnect claims the session)")
			}
			ph.push(confirm)
			awaitEvent(t, c, isState(domain.StateReady))
			if _, err := c.ListConversations(context.Background(), 10); err != nil {
				t.Fatalf("ready after take-over: %v", err)
			}
		})
	}
}

func TestUnconfirmedTakeOverPausesAgain(t *testing.T) {
	ph := newPhone()
	t2 := fastTiming
	t2.takeOver = 30 * time.Millisecond
	c := newClient(Options{}, ph.factory, t2)
	t.Cleanup(func() { _ = c.Close() })
	for update := range mustPair(t, c) {
		_ = update
	}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitEvent(t, c, isState(domain.StateReady))
	ph.push(alert(gmproto.AlertType_BROWSER_INACTIVE))
	awaitEvent(t, c, isPaused(domain.CauseDisplaced))

	if err := c.UseHere(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitEvent(t, c, isPaused(domain.CauseTakeOverFailed))
	if _, err := c.ListConversations(context.Background(), 10); !errors.Is(err, domain.ErrNotConnected) {
		t.Fatal("a failed take-over must disconnect again")
	}
	if _, err := c.SessionBlob(); err != nil {
		t.Fatal("a failed take-over keeps the session")
	}
	if err := c.UseHere(context.Background()); err != nil { // the user tries again
		t.Fatalf("retry: %v", err)
	}
	ph.push(alert(gmproto.AlertType_BROWSER_ACTIVE))
	awaitEvent(t, c, isState(domain.StateReady))
}

func TestTakeOverConnectFailureStaysPausedWithTheSession(t *testing.T) {
	ph := newPhone()
	c := displacedClient(t, ph)
	ph.connectErr = errBoom
	if err := c.UseHere(context.Background()); err == nil {
		t.Fatal("a failed connect must be reported")
	}
	awaitEvent(t, c, isState(domain.StateActiveElsewhere))
	if _, err := c.SessionBlob(); err != nil {
		t.Fatal("the session must be kept")
	}
	if err := c.Connect(context.Background()); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatal("still paused: only UseHere may connect")
	}
}

func TestUseHereWhileConnectedReclaims(t *testing.T) {
	ph := newPhone()
	c := readyClient(t, ph)
	if err := c.UseHere(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ph.setActive.Load() != 1 {
		t.Fatal("UseHere while connected must call SetActiveSession")
	}
}

func TestUseHereWithoutSession(t *testing.T) {
	c := newTestClient(newPhone(), Options{})
	defer c.Close()
	if err := c.UseHere(context.Background()); !errors.Is(err, domain.ErrNotPaired) {
		t.Fatalf("got %v, want ErrNotPaired", err)
	}
}

// A displaced client saves the jar libgm last rotated before disconnecting.
func TestDisplacedFoldsTheCookieJar(t *testing.T) {
	ph := newPhone()
	c := newClient(Options{}, ph.factory, timing{now: time.Now, after: time.After, settleDelay: time.Millisecond, cookieCheck: time.Hour, takeOver: time.Hour})
	t.Cleanup(func() { _ = c.Close() })
	gaiaUpdates(t, c, context.Background())
	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	ph.rotateCookie("SIDCC", "CANARY-before-displaced")
	ph.push(alert(gmproto.AlertType_BROWSER_INACTIVE))
	awaitEvent(t, c, isPaused(domain.CauseDisplaced))
	blob, _ := c.SessionBlob()
	if sessionJar(blob)["SIDCC"] != "CANARY-before-displaced" {
		t.Fatal("the jar must be saved when displaced: a paused client rotates nothing")
	}
}

func TestDeviceNameOnThePhone(t *testing.T) {
	if util.BrowserDetailsMessage.OS != deviceName {
		t.Fatalf("libgm device OS = %q, want %q", util.BrowserDetailsMessage.OS, deviceName)
	}
}

func mustPair(t *testing.T, c *Client) <-chan domain.PairingUpdate {
	t.Helper()
	updates, err := c.StartPairing(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return updates
}

// B1 (code review): two UseHere calls at once (a double click). The second
// meets the first's reservation: it must not pause, and the client must not
// stay marked paused once the first take-over is confirmed.
func TestConcurrentUseHereLeavesNoStalePause(t *testing.T) {
	ph := newPhone()
	c := displacedClient(t, ph)
	ph.connectBlock = make(chan struct{})
	first := make(chan error, 1)
	go func() { first <- c.UseHere(context.Background()) }()
	awaitEvent(t, c, isState(domain.StateTakingOver)) // the first holds the reservation

	if err := c.UseHere(context.Background()); !errors.Is(err, errBusy) {
		t.Fatalf("second UseHere: got %v, want the in-progress error", err)
	}
	close(ph.connectBlock)
	if err := <-first; err != nil {
		t.Fatalf("first UseHere: %v", err)
	}
	ph.push(alert(gmproto.AlertType_BROWSER_ACTIVE))
	ev := awaitEvent(t, c, func(ev domain.Event) bool {
		changed, ok := ev.(domain.ConnStateChanged)
		return ok && (changed.State == domain.StateReady || changed.State == domain.StateActiveElsewhere)
	})
	if ev.(domain.ConnStateChanged).State != domain.StateReady {
		t.Fatal("the losing UseHere must not emit a pause")
	}
	c.mu.Lock()
	paused := c.paused
	c.mu.Unlock()
	if paused {
		t.Fatal("a connected, confirmed client must not stay marked paused")
	}
}

// N2: a confirmation that lands just before the timer must win.
func TestTakeOverTimerYieldsToAConfirmation(t *testing.T) {
	ph := newPhone()
	c := displacedClient(t, ph)
	if err := c.UseHere(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	generation := c.takingOver
	c.mu.Unlock()
	c.confirmTakeOver()                             // the phone confirmed
	c.pause(domain.CauseTakeOverFailed, generation) // the timer fires late
	if _, err := c.ListConversations(context.Background(), 10); err != nil {
		t.Fatalf("a confirmed take-over must stay connected: %v", err)
	}
}
