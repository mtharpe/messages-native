package fake

import "messages-native/internal/domain"

// Displace acts as another device taking the session (BROWSER_INACTIVE): the
// fake pauses, disconnected, keeping its session (docs/architecture.md §15.2).
func (m *Messenger) Displace() {
	m.mu.Lock()
	if !m.paired {
		m.mu.Unlock()
		return
	}
	m.paused = true
	m.state = domain.StateActiveElsewhere
	m.mu.Unlock()
	m.emit(domain.ConnStateChanged{State: domain.StateActiveElsewhere, Cause: domain.CauseDisplaced})
}

// FailNextTakeOver makes the next take-over (UseHere while paused) end in
// Paused with CauseTakeOverFailed, as when the phone does not confirm.
func (m *Messenger) FailNextTakeOver() {
	m.mu.Lock()
	m.failTakeOver = true
	m.mu.Unlock()
}

// SessionClaims reports how many times the fake connected and how many times
// it claimed the session, for the "no automatic take-over" test (R-MM-3).
func (m *Messenger) SessionClaims() (connects, claims int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connects, m.claims
}
