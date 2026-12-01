package app

import (
	"context"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// pairingBuffer holds a QR and the result, so the tee never blocks on a
// pairing screen that is slow to read.
const pairingBuffer = 2

// StartPairing implements view.Backend. It is the only path to the network
// without a session, and the UI calls it only from the consent screen's
// Connect button (R-CO-1). Updates are forwarded to the pairing screen and
// never kept here (R-QR-1/2). On success the Controller binds the phone and
// connects; SessionChanged saves the session.
func (c *Controller) StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error) {
	c.mu.Lock()
	c.status.Cause = domain.CauseNone // the "signed out" notice ends with this click
	c.mu.Unlock()
	c.notify(statusChanged)
	in, err := c.messenger.StartPairing(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan domain.PairingUpdate, pairingBuffer)
	c.goWork(func() {
		defer close(out)
		for u := range in {
			if u.Step == domain.PairingSucceeded {
				c.onPaired()
			}
			select {
			case out <- u:
			case <-ctx.Done():
			case <-c.ctx.Done():
			}
		}
	})
	return out, nil
}

// onPaired records the new pairing. The phone is bound BEFORE connecting, so
// a different phone wipes the old cache before any of its data is written.
func (c *Controller) onPaired() {
	c.setPaired(true)
	c.setBanner(view.BannerUnpairFailed, false)
	c.setBanner(view.BannerLoggedOut, false)
	c.setBanner(view.BannerForeignSession, false)
	c.goWork(func() {
		c.openCache() // the disk cache starts with the pairing (L5)
		c.loadPending()
		if c.bindPhone() {
			c.connect()
		}
	})
}

// UseHere implements view.Backend: the user takes the session on this
// machine. It is the only way out of Paused (R-MM-3): the Messenger goes
// TakingOver, then Ready or back to Paused{TakeOverFailed}, as events.
func (c *Controller) UseHere() {
	if !c.isPaired() {
		return
	}
	c.goWork(func() {
		ctx, cancel := c.requestCtx(config.RequestTimeout)
		defer cancel()
		_ = c.messenger.UseHere(ctx) // the outcome arrives as a state event
	})
}
