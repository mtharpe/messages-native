package fake

import (
	"context"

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
	m.state = domain.StateReady
	m.mu.Unlock()
	m.emit(
		domain.ConnStateChanged{State: domain.StateConnecting},
		domain.ConnStateChanged{State: domain.StateReady},
	)
	return nil
}

// UseHere returns to Ready from ActiveElsewhere; otherwise it does nothing.
func (m *Messenger) UseHere(ctx context.Context) error {
	m.mu.Lock()
	if err := m.guard(ctx); err != nil {
		m.mu.Unlock()
		return err
	}
	if !m.isConnected() {
		m.mu.Unlock()
		return domain.ErrNotConnected
	}
	if m.state != domain.StateActiveElsewhere {
		m.mu.Unlock()
		return nil
	}
	m.state = domain.StateReady
	m.mu.Unlock()
	m.emit(domain.ConnStateChanged{State: domain.StateReady})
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
	m.paired, m.gaiaSession = false, false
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
