package fake

import (
	"context"
	"time"

	"messages-native/internal/domain"
)

// fakeQRURL is not a real pairing URL and carries no key.
const fakeQRURL = "https://support.google.com/messages/?p=web_computer#?c=FAKE"

// pairingUpdateBuffer holds the QR and the result, so the pairing goroutine
// never blocks on a consumer that stopped reading.
const pairingUpdateBuffer = 2

// StartPairing shows one fake QR, then succeeds after Options.PairingDelay.
func (m *Messenger) StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error) {
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.state = domain.StatePairing
	m.workers.Add(1)
	m.mu.Unlock()

	updates := make(chan domain.PairingUpdate, pairingUpdateBuffer)
	m.emit(domain.ConnStateChanged{State: domain.StatePairing})
	updates <- domain.PairingUpdate{Step: domain.PairingQR, QR: domain.NewSecret(fakeQRURL)}
	go m.finishPairing(ctx, updates)
	return updates, nil
}

func (m *Messenger) finishPairing(ctx context.Context, updates chan<- domain.PairingUpdate) {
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

	m.mu.Lock()
	m.paired = true
	m.state = domain.StateConnecting
	m.mu.Unlock()
	updates <- domain.PairingUpdate{Step: domain.PairingSucceeded}
	m.emit(domain.SessionChanged{}, domain.ConnStateChanged{State: domain.StateConnecting})
}

// failPairing ends a pairing attempt. A session that existed before the
// attempt (re-pairing) is kept, and the state returns to Connecting.
func (m *Messenger) failPairing(updates chan<- domain.PairingUpdate, err error) {
	m.mu.Lock()
	m.state = domain.StateUnpaired
	if m.paired {
		m.state = domain.StateConnecting
	}
	state := m.state
	m.mu.Unlock()
	updates <- domain.PairingUpdate{Step: domain.PairingFailed, Err: err}
	m.emit(domain.ConnStateChanged{State: state})
}
