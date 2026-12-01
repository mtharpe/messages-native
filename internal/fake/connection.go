package fake

import (
	"context"
	"fmt"

	"messages-native/internal/domain"
)

// Connect moves to Ready when a session exists.
func (m *Messenger) Connect(ctx context.Context) error {
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return err
	}
	if !m.paired {
		m.mu.Unlock()
		return domain.ErrNotPaired
	}
	if m.paused {
		m.mu.Unlock()
		return fmt.Errorf("%w: paused, use UseHere", domain.ErrInvalidArgument)
	}
	m.connects++
	m.state = domain.StateReady
	m.mu.Unlock()
	m.emit(
		domain.ConnStateChanged{State: domain.StateConnecting},
		domain.ConnStateChanged{State: domain.StateReady},
	)
	return nil
}

// UseHere re-claims the session when connected; when paused (or never
// connected) with a session it takes over: TakingOver, then Ready, or Paused
// with CauseTakeOverFailed after FailNextTakeOver (docs/architecture.md §15.2).
func (m *Messenger) UseHere(ctx context.Context) error {
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return err
	}
	if m.isConnected() && m.state != domain.StateTakingOver {
		m.claims++
		m.mu.Unlock()
		return nil
	}
	if !m.paired {
		m.mu.Unlock()
		return domain.ErrNotPaired
	}
	fail := m.failTakeOver
	m.failTakeOver = false
	m.paused = fail
	m.connects++
	m.claims++ // libgm's postConnect claims the session
	m.state = domain.StateTakingOver
	next, cause := domain.StateReady, domain.CauseNone
	if fail {
		next, cause = domain.StateActiveElsewhere, domain.CauseTakeOverFailed
	}
	m.state = next
	m.mu.Unlock()
	m.emit(
		domain.ConnStateChanged{State: domain.StateTakingOver},
		domain.ConnStateChanged{State: next, Cause: cause},
	)
	return nil
}

// Unpair drops the session. Unpairing while unpaired is a no-op.
func (m *Messenger) Unpair(ctx context.Context) error {
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return err
	}
	if !m.paired && m.state == domain.StateUnpaired {
		m.mu.Unlock()
		return nil
	}
	if m.gaiaSession {
		m.gaiaUnpairs++
	}
	m.paired, m.gaiaSession, m.paused = false, false, false
	m.state = domain.StateUnpaired
	m.mu.Unlock()
	m.emit(domain.ConnStateChanged{State: domain.StateUnpaired})
	return nil
}

// PairedPhoneID returns the fake phone's constant ID while paired.
func (m *Messenger) PairedPhoneID() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", domain.ErrClosed
	}
	if !m.paired {
		return "", domain.ErrNotPaired
	}
	return PhoneID, nil
}

// SessionBlob returns a copy of the fake session.
func (m *Messenger) SessionBlob() (domain.SessionData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.paired { // still answers after Close, like gmclient (R-GA-6)
		return nil, domain.ErrNotPaired
	}
	return domain.SessionData(sessionBlobValue), nil
}
