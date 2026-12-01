package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/session"
)

// quietPeriod is how long a paused Controller is watched for automatic work.
const quietPeriod = 150 * time.Millisecond

// launchWithSession starts a Controller as after a restart with a saved
// session: the keychain has one, the fake is paired and never connected.
func launchWithSession(t *testing.T) (*harness, *Controller) {
	t.Helper()
	h := newHarness(t)
	h.secrets.blob = []byte("saved-session")
	c := h.start()
	return h, c
}

func pausedWith(t *testing.T, c *Controller, cause domain.ConnCause) {
	t.Helper()
	eventually(t, fmt.Sprintf("Paused{%v}", cause), func() bool {
		st := c.Status()
		return st.Paired && st.State == domain.StateActiveElsewhere && st.Cause == cause
	})
}

// ADR §15.3: a launch with a session never connects; it starts paused.
func TestLaunchWithASessionStartsPausedAndNeverConnects(t *testing.T) {
	h, c := launchWithSession(t)
	st := c.Status()
	if !st.Paired || st.State != domain.StateActiveElsewhere || st.Cause != domain.CauseStartedPaused {
		t.Fatalf("first status %+v", st)
	}
	time.Sleep(quietPeriod)
	if connects, claims := h.spy.SessionClaims(); connects != 0 || claims != 0 || h.spy.connects.Load() != 0 {
		t.Fatalf("launch connected: %d connects, %d claims", connects, claims)
	}
	pausedWith(t, c, domain.CauseStartedPaused)
}

// A queued connection cannot pass between stopping the timer and publishing
// Paused, because both happen under the same lock.
func TestDisplacementPublishesPauseBeforeQueuedConnect(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	before := h.spy.connects.Load()
	queued := make(chan struct{})
	finished := make(chan struct{})
	c.afterConnStateLocked = func() {
		go func() {
			close(queued)
			c.connect()
			close(finished)
		}()
		<-queued
	}
	c.onConnState(domain.ConnStateChanged{State: domain.StateActiveElsewhere, Cause: domain.CauseDisplaced})
	<-finished
	if got := h.spy.connects.Load(); got != before {
		t.Fatalf("queued connect crossed Paused: before %d, after %d", before, got)
	}
}

func TestCloseDuringTakingOverSavesFinalCookieJar(t *testing.T) {
	h, c := launchWithSession(t)
	c.onConnState(domain.ConnStateChanged{State: domain.StateTakingOver})
	h.spy.closedBlob = []byte("rotated-cookies-after-close")
	must(t, c.Close())
	if got := string(h.secrets.saved()); got != "rotated-cookies-after-close" {
		t.Fatalf("saved session = %q, want final cookie jar", got)
	}
}

func TestCloseWithUndrainedSessionChangeThenPauseSavesFinalJar(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	entered := make(chan struct{})
	release := make(chan struct{})
	c.beforeEvent = func(ev domain.Event) {
		if _, ok := ev.(domain.SessionChanged); ok {
			close(entered)
			<-release
		}
	}
	h.spy.closedBlob = []byte("rotated-before-pause")
	h.spy.RefreshSession()
	<-entered
	h.spy.Displace()
	closed := make(chan error, 1)
	go func() { closed <- c.Close() }()
	eventually(t, "Close marked the controller closing", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.closing
	})
	close(release)
	must(t, <-closed)
	if got := string(h.secrets.saved()); got != "rotated-before-pause" {
		t.Fatalf("saved session = %q, want final rotated jar", got)
	}
}

// The three Paused causes, each reached the way the app meets it.
var pausedCauses = map[string]func(t *testing.T) (*harness, *Controller){
	"StartedPaused": func(t *testing.T) (*harness, *Controller) {
		h, c := launchWithSession(t)
		pausedWith(t, c, domain.CauseStartedPaused)
		return h, c
	},
	"Displaced": func(t *testing.T) (*harness, *Controller) {
		h := newHarness(t)
		c := h.start()
		h.pair()
		c.scheduleReconnect() // a retry armed while active must not fire into the pause
		h.spy.Displace()
		pausedWith(t, c, domain.CauseDisplaced)
		return h, c
	},
	"TakeOverFailed": func(t *testing.T) (*harness, *Controller) {
		h, c := launchWithSession(t)
		h.spy.FailNextTakeOver()
		c.UseHere()
		pausedWith(t, c, domain.CauseTakeOverFailed)
		return h, c
	},
}

// R-MM-3: in every Paused cause, nothing automatic connects or claims the
// session, nothing drains or sends, no photo is asked, no session is saved.
func TestPausedDoesNothingAutomatic(t *testing.T) {
	for name, reach := range pausedCauses {
		t.Run(name, func(t *testing.T) {
			h, c := reach(t)
			if reconnectArmed(c) { // checked before any trigger: Reconnect itself stops a timer
				t.Fatal("a reconnect timer armed before the pause survived it")
			}
			c.markPainted() // photos would be allowed if the app were active
			addConversations(t, c, oneToOne(0))
			connects, claims := h.spy.SessionClaims()
			saves, _ := h.secrets.counts()
			sends := h.spy.sends.Load()

			// Every trigger the app owns: the reconnect timer, the user's
			// retry button, a direct connect, an outbox ready to drain, a
			// resend, a new message, a photo on screen.
			c.scheduleReconnect()
			c.Reconnect()
			c.connect()
			item := domain.OutboxItem{ID: "tmp-paused", TmpID: "tmp-paused", ConvID: avConvID(0), Text: "queued before", CreatedAt: time.Now()}
			must(t, c.cache().EnqueueOutbox(item))
			c.goLane(c.drainOutbox)
			c.Resend(avConvID(0), "tmp-paused")
			c.Send(avConvID(0), "typed while paused")
			_ = c.Avatar(avConvID(0))
			time.Sleep(quietPeriod)

			if reconnectArmed(c) {
				t.Fatal("a reconnect timer is armed while paused")
			}
			if nc, ncl := h.spy.SessionClaims(); nc != connects || ncl != claims {
				t.Fatalf("paused connected: +%d connects, +%d claims", nc-connects, ncl-claims)
			}
			if h.spy.sends.Load() != sends {
				t.Fatal("a message was sent while paused")
			}
			if calls, _ := h.spy.thumbHistory(); len(calls) != 0 {
				t.Fatal("a photo was asked of the phone while paused")
			}
			items, err := c.cache().Outbox()
			must(t, err)
			if len(items) != 1 || items[0].ID != "tmp-paused" {
				t.Fatalf("outbox while paused: %d items (Send must queue nothing, the old one stays)", len(items))
			}
			if now, _ := h.secrets.counts(); now != saves {
				t.Fatal("the session was saved while paused")
			}
			if st := c.Status(); st.State != domain.StateActiveElsewhere {
				t.Fatalf("left Paused by itself: %v", st.State)
			}
			must(t, c.Close())
			if now, _ := h.secrets.counts(); now != saves {
				t.Fatal("Close saved the session while paused")
			}
			if nc, ncl := h.spy.SessionClaims(); nc != connects || ncl != claims {
				t.Fatal("Close connected")
			}
		})
	}
}

// "Use here" is the only way out: one claim, Ready, then the usual Ready work
// (the held outbox drains). The TakingOver step itself is the Messenger's
// (gmclient and fake tests own it); the Controller only relays the state.
func TestUseHereTakesOverThenWorksAsUsual(t *testing.T) {
	for name, reach := range pausedCauses {
		t.Run(name, func(t *testing.T) {
			h, c := reach(t)
			addConversations(t, c, oneToOne(0))
			item := domain.OutboxItem{ID: "tmp-held", TmpID: "tmp-held", ConvID: avConvID(0), Text: "held", CreatedAt: time.Now()}
			must(t, c.cache().EnqueueOutbox(item))
			_, claims := h.spy.SessionClaims()
			c.UseHere()
			eventually(t, "active again", func() bool { return c.Status().State == domain.StateReady })
			if _, now := h.spy.SessionClaims(); now != claims+1 {
				t.Fatalf("UseHere claimed %d times", now-claims)
			}
			eventually(t, "the held item drained", func() bool {
				items, err := c.cache().Outbox()
				return err == nil && len(items) == 0
			})
		})
	}
}

// Right after pairing the machine connects: the user acted on it (§15.3).
func TestPairingConnectsAtOnce(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	drain(t, updates)
	eventually(t, "Ready after pairing", func() bool { return c.Status().State == domain.StateReady })
	if h.spy.connects.Load() == 0 {
		t.Fatal("pairing did not connect")
	}
}

// R-MM-2: another machine's session is not used and not deleted; the notice
// shows until this machine pairs.
func TestForeignSessionIsIgnoredKeptAndNoticed(t *testing.T) {
	h := newHarness(t)
	h.secrets.blob = []byte("other-machine")
	h.secrets.loadErr = fmt.Errorf("keychain load session: %w", session.ErrForeign)
	c := h.start()
	st := c.Status()
	if st.Paired || st.State != domain.StateUnpaired || !st.HasBanner(view.BannerForeignSession) {
		t.Fatalf("status %+v", st)
	}
	time.Sleep(quietPeriod)
	if _, deletes := h.secrets.counts(); deletes != 0 {
		t.Fatal("the foreign session was deleted")
	}
	if h.spy.connects.Load() != 0 {
		t.Fatal("connected with a foreign session")
	}
	h.secrets.loadErr = nil
	_, updates, err := c.StartGaiaPairing(context.Background(), gaiaPaste())
	must(t, err)
	drain(t, updates)
	eventually(t, "paired, notice gone", func() bool {
		st := c.Status()
		return st.Paired && !st.HasBanner(view.BannerForeignSession)
	})
}

func reconnectArmed(c *Controller) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reconnect != nil
}
