package gmclient

import (
	"context"
	"errors"

	"messages-native/internal/domain"
)

// Several machines, one active (docs/architecture.md §15). libgm's Connect
// always takes the session (postConnect calls SetActiveSession), so a paused
// client stays DISCONNECTED: a connected one would steal the session back on
// any reconnect. Only UseHere leaves Paused (R-MM-3).

// UseHere takes the session for this device. Connected: re-claim it with
// SetActiveSession, as for a re-arm. Otherwise, with a session, it is the
// take-over: TakingOver, Connect (whose postConnect claims the session), then
// Ready when the phone confirms or Paused{TakeOverFailed} after the timeout.
func (c *Client) UseHere(ctx context.Context) error {
	c.mu.Lock()
	if err := c.guard(ctx); err != nil {
		c.mu.Unlock()
		return err
	}
	connected, proto := c.connected, c.proto
	c.mu.Unlock()

	if connected && proto != nil {
		if err := proto.SetActiveSession(ctx); err != nil {
			return wrapErr(err)
		}
		return nil
	}
	// connect reserves the client and checks the session in one critical
	// section; paused is cleared only when the connection is up (B1).
	err := c.connect(ctx, true)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errBusy), errors.Is(err, domain.ErrNotPaired), errors.Is(err, domain.ErrClosed):
		return err // not our attempt, or nothing to take over: state untouched
	}
	c.pauseAfterFailedConnect(err)
	return err
}

// pauseAfterFailedConnect: a take-over whose connect failed goes back to
// Paused (the session is kept), unless the session itself was lost (the
// connect path already reported Unpaired).
func (c *Client) pauseAfterFailedConnect(err error) {
	c.mu.Lock()
	keep := c.session != nil && !c.closed && !c.connected && !c.connecting
	if keep {
		c.paused = true
	}
	c.mu.Unlock()
	if keep {
		c.setStateCause(domain.StateActiveElsewhere, causeOf(err), err)
	}
}

// confirmTakeOver ends a take-over when the phone confirms (BROWSER_ACTIVE
// or the first data), and moves a client paused in a connected state back to
// Ready.
func (c *Client) confirmTakeOver() {
	c.mu.Lock()
	confirmed := c.takingOver != 0 && c.takingOver == c.generation && c.connected
	if confirmed {
		c.takingOver = 0
	}
	c.mu.Unlock()
	if confirmed {
		c.log.Info().Msg("take-over confirmed")
		c.setState(domain.StateReady, nil)
	}
}

// takeOverTimer pauses again when the phone has not confirmed in time.
func (c *Client) takeOverTimer(stop context.Context, generation uint64) {
	defer c.workers.Done()
	select {
	case <-stop.Done():
		return
	case <-c.done:
		return
	case <-c.timing.after(c.timing.takeOver):
	}
	c.log.Warn().Msg("take-over not confirmed by the phone")
	c.pause(domain.CauseTakeOverFailed, generation)
}

// displaced pauses the client: it folds the live cookie jar into the session
// (R-GA-6), disconnects and keeps the session. No watchdog, reconnect or
// SetActiveSession runs until UseHere (R-MM-3): they all need a connection.
func (c *Client) displaced(cause domain.ConnCause) { c.pause(cause, 0) }

// pause is displaced; with takeOver != 0 it pauses only if that take-over is
// still unconfirmed, re-checked under the same lock as the disconnect (N2).
func (c *Client) pause(cause domain.ConnCause, takeOver uint64) {
	c.mu.Lock()
	live, generation := c.proto, c.generation
	connected := c.connected
	c.mu.Unlock()
	jarChanged := connected && live != nil && c.saveRotatedJar(live, generation)

	c.mu.Lock()
	if c.generation != generation || c.session == nil || (takeOver != 0 && c.takingOver != takeOver) {
		c.mu.Unlock()
		if jarChanged { // the jar was saved into the session: still tell the app (N1)
			c.emit(domain.SessionChanged{})
		}
		return // replaced, confirmed, unpaired or closed meanwhile
	}
	live = c.dropConnection()
	c.paused, c.takingOver = true, 0
	c.state = domain.StateActiveElsewhere
	c.mu.Unlock()
	if live != nil {
		live.Disconnect()
	}
	c.log.Info().Stringer("cause", cause).Msg("paused: the session is active on another device")
	events := []domain.Event{domain.ConnStateChanged{State: domain.StateActiveElsewhere, Cause: cause}}
	if jarChanged {
		events = append([]domain.Event{domain.SessionChanged{}}, events...)
	}
	c.emit(events...)
}
