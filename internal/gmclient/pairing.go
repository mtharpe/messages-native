package gmclient

import (
	"context"
	"errors"
	"fmt"

	"messages-native/internal/domain"
)

// errPairingTimedOut: no phone scanned any of the QR codes.
var errPairingTimedOut = fmt.Errorf("pairing timed out: %w", context.DeadlineExceeded)

// pairingRun is one pairing attempt. The run only changes the client while it
// is still c.pairing: Unpair or Close can abandon it at any time.
type pairingRun struct {
	paired chan struct{}
	cancel context.CancelFunc
}

func (r *pairingRun) signalPaired() {
	select {
	case r.paired <- struct{}{}:
	default:
	}
}

// StartPairing registers with the relay and shows QR codes, refreshed every
// qrLifetime, until the phone scans one, qrAttempts codes expire, ctx is
// cancelled, Unpair or Close is called. This is the first network use (R-CO-1).
func (c *Client) StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error) {
	c.mu.Lock()
	if err := c.guard(ctx); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if c.pairing != nil || c.connected || c.connecting {
		c.mu.Unlock()
		return nil, fmt.Errorf("%w: pairing or connection in progress", domain.ErrInvalidArgument)
	}
	c.generation++
	ref := &protoRef{}
	proto, err := c.newProto(nil, c.handlerFor(c.generation, ref), c.libgmLog)
	if err != nil {
		c.mu.Unlock()
		return nil, wrapErr(err)
	}
	ref.set(proto)
	runCtx, cancel := context.WithCancel(ctx)
	run := &pairingRun{paired: make(chan struct{}, 1), cancel: cancel}
	c.pairing, c.proto, c.state = run, proto, domain.StatePairing
	c.workers.Add(1)
	c.mu.Unlock()

	// Room for every QR plus the result: the run never blocks on a reader.
	updates := make(chan domain.PairingUpdate, qrAttempts+1)
	c.emit(domain.ConnStateChanged{State: domain.StatePairing})
	go c.runPairing(runCtx, proto, run, updates)
	return updates, nil
}

func (c *Client) runPairing(ctx context.Context, proto protocol, run *pairingRun, updates chan<- domain.PairingUpdate) {
	defer c.workers.Done()
	defer close(updates)
	defer run.cancel()

	err := c.showQRCodes(ctx, proto, run, updates)
	proto.Disconnect() // libgm stops writing AuthData before it is marshalled
	if err == nil {
		c.finishPairing(proto, run, updates)
		return
	}
	if c.isClosed() {
		err = domain.ErrClosed
	}
	c.failPairing(run, updates, err)
}

// showQRCodes sends QR codes until the phone pairs (nil) or the run fails.
// The QR URL is key material: it only goes into the update (R-QR-1).
func (c *Client) showQRCodes(ctx context.Context, proto protocol, run *pairingRun, updates chan<- domain.PairingUpdate) error {
	if err := proto.FetchConfig(ctx); err != nil {
		return err
	}
	qr, err := proto.StartLogin(ctx)
	if err != nil {
		return err
	}
	for shown := 1; ; shown++ {
		updates <- domain.PairingUpdate{Step: domain.PairingQR, QR: domain.NewSecret(qr)}
		qr = "" // drop our reference (R-QR-2)
		select {
		case <-run.paired:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-c.timing.after(c.timing.qrLifetime):
		}
		if shown >= qrAttempts {
			return errPairingTimedOut
		}
		if qr, err = proto.RefreshPhoneRelay(); err != nil {
			return err
		}
	}
}

// finishPairing keeps the new session, unless the run was abandoned
// meanwhile (Unpair, Close). The app then calls Connect, which waits
// settleDelay first.
func (c *Client) finishPairing(proto protocol, run *pairingRun, updates chan<- domain.PairingUpdate) {
	data, err := proto.MarshalSession()
	if err != nil {
		c.failPairing(run, updates, err)
		return
	}
	c.mu.Lock()
	if c.pairing != run {
		c.mu.Unlock()
		updates <- domain.PairingUpdate{Step: domain.PairingFailed, Err: context.Canceled}
		return
	}
	c.setSession(data)
	c.pairedAt = c.timing.now()
	c.pairing, c.proto = nil, nil
	c.generation++
	c.state = domain.StateConnecting
	c.mu.Unlock()
	c.log.Info().Msg("paired")
	updates <- domain.PairingUpdate{Step: domain.PairingSucceeded}
	c.emit(domain.SessionChanged{}, domain.ConnStateChanged{State: domain.StateConnecting})
}

// failPairing ends the attempt. A session that existed before is kept. An
// abandoned run only reports to its own channel.
func (c *Client) failPairing(run *pairingRun, updates chan<- domain.PairingUpdate, err error) {
	if !errors.Is(err, context.Canceled) && !errors.Is(err, domain.ErrClosed) &&
		!errors.Is(err, context.DeadlineExceeded) && !isPortError(err) {
		err = wrapErr(err)
	}
	c.mu.Lock()
	owned := c.pairing == run
	state := domain.StateUnpaired
	if owned {
		c.pairing, c.proto = nil, nil
		c.generation++
		if c.session != nil {
			state = domain.StateConnecting
		}
		c.state = state
	}
	c.mu.Unlock()
	c.log.Info().Str("class", string(classify(err))).Msg("pairing failed")
	updates <- domain.PairingUpdate{Step: domain.PairingFailed, Err: err}
	if owned {
		c.emit(domain.ConnStateChanged{State: state})
	}
}

func (c *Client) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// portErrors are already mapped (gaia_errors.go): failPairing keeps them.
var portErrors = []error{
	domain.ErrInvalidArgument, domain.ErrProtocol, domain.ErrWrongEmoji, domain.ErrCookiesRejected,
	domain.ErrNoPhoneOnAccount, domain.ErrPhoneUnreachable, domain.ErrPairingCancelled, domain.ErrPairingTimeout,
}

func isPortError(err error) bool {
	for _, target := range portErrors {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
