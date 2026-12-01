package gmclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"messages-native/internal/domain"
)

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
	session, wait, err := c.beginConnect(ctx)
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
	c.setState(domain.StateConnecting, nil)

	result := make(chan connectResult, 1)
	go func() { result <- connectResult{err: proto.Connect(attemptCtx)} }()
	select {
	case <-ctx.Done():
		stopAttempt() // stops a long poll that libgm may start later
		proto.Disconnect()
		c.setStateCause(domain.StateError, domain.CauseNone, ctx.Err())
		return ctx.Err()
	case res := <-result:
		if res.err != nil {
			stopAttempt()
			proto.Disconnect()
			return c.connectFailed(res.err)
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
	c.workers.Add(1)
	c.mu.Unlock()
	go c.watchCookieJar(attemptCtx, proto, generation)
	c.setState(domain.StateReady, nil)
	return nil
}

// connectFailed maps a handshake error: a rejected session is dropped, any
// other error keeps it (R-KC-3).
func (c *Client) connectFailed(err error) error {
	if isSessionFatal(err) {
		c.sessionLost()
		return domain.ErrSessionRevoked
	}
	wrapped := wrapErr(err)
	c.setStateCause(domain.StateError, causeOf(err), wrapped)
	return wrapped
}

// beginConnect checks preconditions. A nil session with a nil error means
// already connected.
func (c *Client) beginConnect(ctx context.Context) ([]byte, time.Duration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.guard(ctx); err != nil {
		return nil, 0, err
	}
	if c.connected {
		return nil, 0, nil
	}
	if c.pairing != nil || c.connecting {
		return nil, 0, fmt.Errorf("%w: pairing or connection in progress", domain.ErrInvalidArgument)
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

// UseHere reclaims the single active web session (after ActiveElsewhere).
func (c *Client) UseHere(ctx context.Context) error {
	proto, err := c.liveProtocol(ctx)
	if err != nil {
		return err
	}
	if err := proto.SetActiveSession(ctx); err != nil {
		return wrapErr(err)
	}
	c.recoverTo(domain.StateActiveElsewhere)
	return nil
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
