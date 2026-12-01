package app

import (
	"context"
	"errors"
	"maps"
	"sync"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/gaiacookies"
)

// gaiaState holds the parsed cookies of one paste between attempts
// (docs/architecture.md §14.2: "Try again" while attempts remain, then the
// cookies are dropped). Its lock is never held while calling the Messenger
// or taking c.mu.
type gaiaState struct {
	mu      sync.Mutex
	cookies domain.GoogleCookies // the held copy; Clear drops it
	left    int                  // attempts this paste still allows
	gen     uint64               // bumped by every new paste and cancel
	stop    context.CancelFunc   // cancels the running attempt
	running bool                 // an attempt of this gen has not ended yet
	done    chan struct{}        // closed when the last started worker returns
}

// gaiaDropErrs end a paste: the cookies are bad (rejected), the user said no
// (on the phone or with Cancel), or the app is closing. Other failures (a
// wrong emoji, a timeout, an unreachable phone) keep them for "Try again".
var gaiaDropErrs = []error{
	domain.ErrCookiesRejected, domain.ErrInvalidArgument, domain.ErrPairingCancelled,
	context.Canceled, domain.ErrClosed,
}

// gaiaErrClasses are the errors a GaiaUpdate may carry. Anything else becomes
// domain.ErrProtocol, so no text from below (a URL, a response) ever reaches
// the UI, whatever gmclient wraps (R-GA-10).
var gaiaErrClasses = []error{
	domain.ErrWrongEmoji, domain.ErrPairingTimeout, domain.ErrCookiesRejected,
	domain.ErrPhoneUnreachable, domain.ErrNoPhoneOnAccount, domain.ErrPairingCancelled,
	context.Canceled, context.DeadlineExceeded, domain.ErrClosed, domain.ErrNotConnected,
	domain.ErrInvalidArgument,
}

// StartGaiaPairing implements view.Backend: parse, zero the paste at once,
// hold the cookies, start attempt 1 (R-GA-2, ADR §14.3). Only the paste
// screen's Connect calls it, after consent (R-CO-1).
func (c *Controller) StartGaiaPairing(ctx context.Context, paste []byte) (view.GaiaPaste, <-chan view.GaiaUpdate, error) {
	cookies, missing, err := gaiacookies.Parse(paste)
	clear(paste)
	c.CancelGaiaPairing() // a new paste replaces any pairing in progress
	if err != nil {
		return view.GaiaPaste{}, nil, err
	}
	info := view.GaiaPaste{Found: cookies.Len(), Total: len(config.GaiaCookieNames()), Missing: missing}
	if len(missing) > 0 {
		cookies.Clear()
		return info, nil, view.ErrCookiesMissing
	}
	g := c.gaia
	g.mu.Lock()
	g.cookies, g.left = cookies, config.GaiaPairAttempts
	g.mu.Unlock()
	c.mu.Lock()
	c.status.Cause = domain.CauseNone // the "signed out" notice ends with this click
	c.mu.Unlock()
	c.notify(statusChanged)
	updates, err := c.RetryGaiaPairing(ctx)
	return info, updates, err
}

// RetryGaiaPairing implements view.Backend: one more attempt with the held
// cookies. It returns at once; the Messenger call (FetchConfig, up to
// config.GaiaConfigTimeout) runs on a worker, and its failure arrives on the
// channel like any other.
func (c *Controller) RetryGaiaPairing(ctx context.Context) (<-chan view.GaiaUpdate, error) {
	g := c.gaia
	g.mu.Lock()
	if g.left == 0 || g.cookies.Len() == 0 {
		g.mu.Unlock()
		return nil, view.ErrNoPairingAttempt
	}
	if g.running { // one attempt at a time: Retry is for after a failure
		g.mu.Unlock()
		return nil, view.ErrPairingInProgress
	}
	g.left--
	g.running = true
	gen, left := g.gen, g.left
	attempt, stop := context.WithCancel(ctx)
	g.stop = stop
	// A cancelled attempt of an earlier paste may still be tearing down in
	// the Messenger; this one starts after it, never alongside it.
	previous, done := g.done, make(chan struct{})
	g.done = done
	// The Messenger clones what it is given; this copy only lets a
	// concurrent Cancel clear the held map without racing that clone.
	handover := domain.NewGoogleCookies(maps.Clone(g.cookies.Reveal()))
	g.mu.Unlock()

	out := make(chan view.GaiaUpdate, pairingBuffer)
	started := c.goWork(func() {
		defer close(done)
		defer close(out)
		defer stop()
		defer func() {
			if c.beforeGaiaEnd != nil {
				c.beforeGaiaEnd() // test seam: the last update is out, the worker is not done
			}
			c.gaiaEnded(gen)
		}()
		if previous != nil {
			<-previous
		}
		in, err := c.messenger.StartGaiaPairing(attempt, handover)
		handover.Clear()
		if err != nil {
			c.sendGaia(attempt, out, view.GaiaUpdate{Step: domain.PairingFailed, Err: gaiaErrClass(err), AttemptsLeft: c.gaiaFailed(gen, left, err)})
			return
		}
		for u := range in {
			if gu, ok := c.gaiaStep(attempt, gen, left, u); ok {
				c.sendGaia(attempt, out, gu)
			}
		}
	})
	if !started { // closing: nothing runs, nothing is held
		handover.Clear()
		stop()
		c.CancelGaiaPairing()
		close(out)
		close(done)
	}
	return out, nil
}

// CancelGaiaPairing implements view.Backend: stop the attempt and drop the
// held cookies. Also run on Close and on every wipe.
func (c *Controller) CancelGaiaPairing() {
	g := c.gaia
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gen++
	if g.stop != nil {
		g.stop()
		g.stop = nil
	}
	g.cookies.Clear()
	g.left = 0
	g.running = false // a stopped attempt of an older gen touches nothing
}

// gaiaEnded marks the attempt of gen over, if it is still the current one.
// gaiaFailed and gaiaDrop already did, before the last update went out, so
// a "Try again" clicked on that update is never refused.
func (c *Controller) gaiaEnded(gen uint64) {
	g := c.gaia
	g.mu.Lock()
	defer g.mu.Unlock()
	if gen == g.gen {
		g.running = false
	}
}

// gaiaStep turns a Messenger update into a view update and acts on it.
func (c *Controller) gaiaStep(attempt context.Context, gen uint64, left int, u domain.PairingUpdate) (view.GaiaUpdate, bool) {
	switch u.Step {
	case domain.PairingEmoji:
		return view.GaiaUpdate{Step: u.Step, Emoji: u.Emoji, Deadline: c.deps.Now().Add(config.GaiaConfirmTimeout)}, true
	case domain.PairingSucceeded:
		g := c.gaia
		g.mu.Lock()
		if gen != g.gen || attempt.Err() != nil || c.ctx.Err() != nil {
			g.mu.Unlock()
			return view.GaiaUpdate{}, false
		}
		g.cookies.Clear()
		g.left = 0
		g.running = false
		// Success commits under gaia.mu: a cancellation or replacement that
		// got the lock first makes this update stale. Notify only after unlock;
		// a listener is allowed to call CancelGaiaPairing synchronously.
		g.mu.Unlock()
		c.onPaired()
		return view.GaiaUpdate{Step: u.Step}, true
	case domain.PairingFailed:
		return view.GaiaUpdate{Step: u.Step, Err: gaiaErrClass(u.Err), AttemptsLeft: c.gaiaFailed(gen, left, u.Err)}, true
	default: // a QR has no place in this flow
		return view.GaiaUpdate{}, false
	}
}

// gaiaFailed decides whether the held cookies survive a failed attempt and
// returns the attempts left (0: they were dropped). A stale attempt (a new
// paste or a cancel came since) touches nothing.
func (c *Controller) gaiaFailed(gen uint64, left int, err error) int {
	g := c.gaia
	g.mu.Lock()
	defer g.mu.Unlock()
	if gen != g.gen {
		return 0
	}
	g.running = false
	drop := left == 0
	for _, target := range gaiaDropErrs {
		drop = drop || errors.Is(err, target)
	}
	if drop {
		g.cookies.Clear()
		g.left = 0
	}
	return g.left
}

// gaiaErrClass keeps only a known error class (see gaiaErrClasses).
func gaiaErrClass(err error) error {
	for _, class := range gaiaErrClasses {
		if errors.Is(err, class) {
			return class
		}
	}
	return domain.ErrProtocol
}

// sendGaia delivers u. The channel has room for the at most two updates of an
// attempt, so the first try succeeds; the select only guards a stuck reader.
func (c *Controller) sendGaia(attempt context.Context, out chan<- view.GaiaUpdate, u view.GaiaUpdate) {
	select {
	case out <- u:
		return
	default:
	}
	select {
	case out <- u:
	case <-attempt.Done():
	case <-c.ctx.Done():
	}
}
