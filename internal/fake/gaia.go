package fake

import (
	"context"
	"fmt"
	"time"

	"messages-native/internal/domain"
)

// fakeEmojis are the pictures the fake shows in turn, so a retry shows a new
// one, as libgm does.
var fakeEmojis = []string{"🧹", "🦊", "🍋", "🚲"}

// StartGaiaPairing shows one emoji, then succeeds after Options.PairingDelay,
// or fails with the error set by FailNextGaiaPairing. It keeps no cookie
// value, only the fact that cookies were given (R-GA-10).
func (m *Messenger) StartGaiaPairing(ctx context.Context, cookies domain.GoogleCookies) (<-chan domain.PairingUpdate, error) {
	if cookies.Len() == 0 {
		return nil, fmt.Errorf("%w: no cookies", domain.ErrInvalidArgument)
	}
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.state = domain.StatePairing
	emoji := fakeEmojis[m.gaiaAttempts%len(fakeEmojis)]
	m.gaiaAttempts++
	outcome := m.gaiaOutcome
	m.gaiaOutcome = nil
	m.workers.Add(1)
	m.mu.Unlock()

	updates := make(chan domain.PairingUpdate, pairingUpdateBuffer)
	m.emit(domain.ConnStateChanged{State: domain.StatePairing})
	updates <- domain.PairingUpdate{Step: domain.PairingEmoji, Emoji: emoji}
	go m.finishGaiaPairing(ctx, updates, outcome)
	return updates, nil
}

func (m *Messenger) finishGaiaPairing(ctx context.Context, updates chan<- domain.PairingUpdate, outcome error) {
	defer m.workers.Done()
	defer close(updates)

	timer := time.NewTimer(m.opts.PairingDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		m.failPairing(updates, ctx.Err())
		return
	case <-m.done:
		updates <- domain.PairingUpdate{Step: domain.PairingFailed, Err: domain.ErrClosed}
		return
	}
	if outcome != nil {
		m.failPairing(updates, outcome)
		return
	}
	m.mu.Lock()
	m.paired, m.gaiaSession = true, true
	m.state = domain.StateConnecting
	m.mu.Unlock()
	updates <- domain.PairingUpdate{Step: domain.PairingSucceeded}
	m.emit(domain.SessionChanged{}, domain.ConnStateChanged{State: domain.StateConnecting})
}

// FailNextGaiaPairing makes the next StartGaiaPairing show its emoji, then
// fail with err (domain.ErrWrongEmoji, ErrPairingTimeout, ErrCookiesRejected...).
func (m *Messenger) FailNextGaiaPairing(err error) {
	m.mu.Lock()
	m.gaiaOutcome = err
	m.mu.Unlock()
}

// GaiaLoggedOut acts as Google ending the account session (the user signed
// out the browser session the cookies came from): the session is dropped and
// the state is Unpaired with CauseAuth, as gmclient reports it (R-GA-7).
func (m *Messenger) GaiaLoggedOut() {
	m.mu.Lock()
	m.paired, m.gaiaSession = false, false
	m.state = domain.StateUnpaired
	m.mu.Unlock()
	m.emit(domain.ConnStateChanged{State: domain.StateUnpaired, Cause: domain.CauseAuth, Err: domain.ErrSessionRevoked})
}

// GaiaUnpairs counts Unpair calls on a Google-account session (the Gaia
// unpair), for tests.
func (m *Messenger) GaiaUnpairs() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gaiaUnpairs
}
