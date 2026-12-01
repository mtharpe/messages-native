package gmclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"messages-native/internal/domain"
)

// errBusy: another pairing or connect holds the client. A take-over that
// meets it leaves the paused flag to the attempt in flight.
var errBusy = fmt.Errorf("%w: pairing or connection in progress", domain.ErrInvalidArgument)

// connectResult is the outcome of the libgm handshake.
type connectResult struct{ err error }

// Connect opens the connection with the saved session. Right after pairing
// it first waits until settleDelay has passed, or the phone drops the new
// pairing. ctx bounds the wait and the handshake; once connected, the long
// poll lives until Unpair, a fatal error or Close, not until ctx ends.
//
// On failure the state is StateError with a Cause: CauseNetwork or
// CauseServer mean the app may call Connect again later.
func (c *Client) Connect(ctx context.Context) error {
	return c.connect(ctx, false)
}

// connect is Connect, or with takeOver the connection UseHere opens from
// Paused: it ends in StateTakingOver instead of StateReady, and the phone's
// confirmation (or the take-over timer) finishes it (takeover.go).
func (c *Client) connect(ctx context.Context, takeOver bool) error {
	session, wait, err := c.beginConnect(ctx, takeOver)
	if err != nil || session == nil {
		return err
	}
	defer c.endConnect()
	if wait > 0 {
		select {
		case <-c.timing.after(wait):
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return domain.ErrClosed
		}
	}

	attemptCtx, stopAttempt := context.WithCancel(c.lifetime)
	ref := &protoRef{}
	c.mu.Lock()
	c.generation++
	generation := c.generation
	c.mu.Unlock()
	proto, err := c.newProto(session, c.handlerFor(generation, ref), c.libgmLog)
	if err != nil {
		stopAttempt()
		return wrapCreateErr(err)
	}
	ref.set(proto)
	if takeOver { // emitted only by the attempt that holds the reservation
		c.setStateCause(domain.StateTakingOver, domain.CauseNone, nil)
	} else {
		c.setState(domain.StateConnecting, nil)
	}

	result := make(chan connectResult, 1)
	go func() { result <- connectResult{err: proto.Connect(attemptCtx)} }()
	select {
	case <-ctx.Done():
		stopAttempt() // stops a long poll that libgm may start later
		proto.Disconnect()
		if !takeOver { // a take-over reports Paused instead (UseHere)
			c.setStateCause(domain.StateError, domain.CauseNone, ctx.Err())
		}
		return ctx.Err()
	case res := <-result:
		if res.err != nil {
			stopAttempt()
			proto.Disconnect()
			return c.connectFailed(res.err, takeOver)
		}
	}

	c.mu.Lock()
	if c.closed || c.generation != generation {
		c.mu.Unlock()
		stopAttempt()
		proto.Disconnect()
		return domain.ErrClosed
	}
	c.proto, c.connected, c.stopConn = proto, true, stopAttempt
	c.paused = false // cleared with the connection, under the same lock (B1)
	c.workers.Add(1)
	if takeOver {
		c.takingOver = generation
		c.workers.Add(1)
	}
	c.mu.Unlock()
	go c.watchCookieJar(attemptCtx, proto, generation)
	if takeOver {
		go c.takeOverTimer(attemptCtx, generation)
		return nil
	}
	c.setState(domain.StateReady, nil)
	return nil
}

// connectFailed maps a handshake error: a rejected session is dropped, any
// other error keeps it (R-KC-3).
// A failed take-over reports nothing here: UseHere pauses again.
func (c *Client) connectFailed(err error, takeOver bool) error {
	if isSessionFatal(err) {
		c.sessionLost()
		return domain.ErrSessionRevoked
	}
	wrapped := wrapErr(err)
	if !takeOver {
		c.setStateCause(domain.StateError, causeOf(err), wrapped)
	}
	return wrapped
}

// beginConnect checks preconditions. A nil session with a nil error means
// already connected.
func (c *Client) beginConnect(ctx context.Context, takeOver bool) ([]byte, time.Duration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.guard(ctx); err != nil {
		return nil, 0, err
	}
	if c.connected {
		return nil, 0, nil
	}
	if c.paused && !takeOver {
		// Only the user's "Use here" may take the session back (R-MM-3).
		return nil, 0, fmt.Errorf("%w: paused, use UseHere", domain.ErrInvalidArgument)
	}
	if c.pairing != nil || c.connecting {
		return nil, 0, errBusy
	}
	if c.session == nil {
		return nil, 0, domain.ErrNotPaired
	}
	c.connecting = true
	wait := c.pairedAt.Add(c.timing.settleDelay).Sub(c.timing.now())
	return append([]byte(nil), c.session...), wait, nil
}

func (c *Client) endConnect() {
	c.mu.Lock()
	c.connecting = false
	c.mu.Unlock()
}

// wrapCreateErr keeps ErrSessionCorrupt for the app's delete matrix.
func wrapCreateErr(err error) error {
	if errors.Is(err, domain.ErrSessionCorrupt) {
		return domain.ErrSessionCorrupt
	}
	return wrapErr(err)
}

// Unpair removes this device from the phone (best effort) and always drops
// the local session. It also abandons a pairing in progress. On an error the
// app tells the user to remove the device from the phone (§7).
func (c *Client) Unpair(ctx context.Context) error {
	c.mu.Lock()
	if err := c.guard(ctx); err != nil {
		c.mu.Unlock()
		return err
	}
	session := c.session
	run := c.pairing
	c.pairing = nil
	if run != nil {
		run.cancel()
		c.proto = nil // the pairing protocol: the run disconnects it
	}
	live := c.dropConnection()
	c.setSession(nil)
	c.paused = false
	wasUnpaired := session == nil && c.state == domain.StateUnpaired && run == nil
	c.state = domain.StateUnpaired
	c.mu.Unlock()
	c.routing.clear()
	if wasUnpaired {
		return nil
	}

	var remoteErr error
	if session != nil { // never ask the phone to unpair a client it never paired
		if live == nil {
			live, remoteErr = c.newProto(session, func(any) {}, c.libgmLog)
		}
		if live != nil {
			// Best effort and bounded (R-GA-8): the local session is dropped
			// whatever the phone or Google answers.
			unpairCtx, cancel := context.WithTimeout(ctx, remoteUnpairTimeout)
			remoteErr = live.Unpair(unpairCtx)
			cancel()
		}
	}
	if live != nil {
		live.Disconnect()
	}
	c.emit(domain.ConnStateChanged{State: domain.StateUnpaired})
	if remoteErr != nil {
		return wrapCreateErr(remoteErr)
	}
	return nil
}
