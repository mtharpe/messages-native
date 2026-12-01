package preview

import (
	"context"
	"errors"
	"maps"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/gaiacookies"
)

// gaiaHeld is the preview's stand-in for the Controller's held cookies: the
// same retry budget, without the Controller's stale-attempt bookkeeping.
type gaiaHeld struct {
	cookies domain.GoogleCookies
	left    int
}

// StartGaiaPairing implements view.Backend over the fake's Gaia flow: one
// emoji, then success after Options.PairingDelay.
func (b *Backend) StartGaiaPairing(ctx context.Context, paste []byte) (view.GaiaPaste, <-chan view.GaiaUpdate, error) {
	cookies, missing, err := gaiacookies.Parse(paste)
	clear(paste)
	b.CancelGaiaPairing()
	if err != nil {
		return view.GaiaPaste{}, nil, err
	}
	info := view.GaiaPaste{Found: cookies.Len(), Total: len(config.GaiaCookieNames()), Missing: missing}
	if len(missing) > 0 {
		cookies.Clear()
		return info, nil, view.ErrCookiesMissing
	}
	b.mu.Lock()
	b.gaia = gaiaHeld{cookies: cookies, left: config.GaiaPairAttempts}
	b.mu.Unlock()
	updates, err := b.RetryGaiaPairing(ctx)
	return info, updates, err
}

// RetryGaiaPairing implements view.Backend.
func (b *Backend) RetryGaiaPairing(ctx context.Context) (<-chan view.GaiaUpdate, error) {
	b.mu.Lock()
	if b.gaia.left == 0 || b.gaia.cookies.Len() == 0 {
		b.mu.Unlock()
		return nil, view.ErrNoPairingAttempt
	}
	b.gaia.left--
	left := b.gaia.left
	handover := domain.NewGoogleCookies(maps.Clone(b.gaia.cookies.Reveal()))
	b.mu.Unlock()
	in, err := b.fake.StartGaiaPairing(ctx, handover)
	handover.Clear()
	out := make(chan view.GaiaUpdate, 2)
	if err != nil {
		out <- view.GaiaUpdate{Step: domain.PairingFailed, Err: err, AttemptsLeft: b.gaiaFailed(err, left)}
		close(out)
		return out, nil
	}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer close(out)
		for u := range in {
			gu := view.GaiaUpdate{Step: u.Step, Emoji: u.Emoji, Err: u.Err}
			switch u.Step {
			case domain.PairingEmoji:
				gu.Deadline = b.opts.Now().Add(config.GaiaConfirmTimeout)
			case domain.PairingSucceeded:
				b.CancelGaiaPairing()
				b.clearLogoutBanners()
				b.goConnect()
			case domain.PairingFailed:
				gu.AttemptsLeft = b.gaiaFailed(u.Err, left)
			}
			select {
			case out <- gu:
			case <-b.done:
			}
		}
	}()
	return out, nil
}

// CancelGaiaPairing implements view.Backend.
func (b *Backend) CancelGaiaPairing() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gaia.cookies.Clear()
	b.gaia.left = 0
}

// gaiaFailed keeps the cookies for "Try again" unless the failure ends the
// paste, as the Controller does.
func (b *Backend) gaiaFailed(err error, left int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, end := range []error{domain.ErrCookiesRejected, domain.ErrPairingCancelled, context.Canceled, domain.ErrClosed} {
		if errors.Is(err, end) {
			left = 0
		}
	}
	if left == 0 {
		b.gaia.cookies.Clear()
	}
	b.gaia.left = min(b.gaia.left, left)
	return b.gaia.left
}

// clearLogoutBanners drops the logout banners once paired again, as the
// Controller does.
func (b *Backend) clearLogoutBanners() {
	b.mu.Lock()
	b.removeBannerLocked(view.BannerLoggedOut)
	b.removeBannerLocked(view.BannerUnpairFailed)
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.StatusChanged})
}
