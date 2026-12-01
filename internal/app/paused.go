package app

import "messages-native/internal/domain"

// Several machines, one active (docs/architecture.md §15, R-MM-3). Connecting
// takes the session from the other machines (libgm's postConnect), so a
// paused machine never connects by itself: only the user's "Use here" does.
// Paused is StateActiveElsewhere, whatever its cause (StartedPaused at
// launch, Displaced, TakeOverFailed); TakingOver is "Use here" in progress,
// driven by the Messenger.

// pausedLocked reports whether automatic connection work must not run:
// paused, or a take-over in progress. Call with c.mu held.
func (c *Controller) pausedLocked() bool {
	return c.status.State == domain.StateActiveElsewhere || c.status.State == domain.StateTakingOver
}

func (c *Controller) isPaused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pausedLocked()
}

// stopReconnectLocked cancels a pending reconnect: one armed before the
// pause must not fire into it. Call with c.mu held.
func (c *Controller) stopReconnectLocked() {
	if c.reconnect != nil {
		c.reconnect.Stop()
		c.reconnect = nil
	}
	c.backoff = 0
}
