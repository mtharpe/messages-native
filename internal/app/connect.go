package app

import (
	"errors"
	"time"

	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// connect opens the connection with the current session. One attempt at a
// time; state changes arrive as events. A corrupt session is deleted and the
// user re-pairs (R-KC-6); a network or server failure retries with backoff.
func (c *Controller) connect() {
	c.mu.Lock()
	if c.connecting || c.ctx.Err() != nil || c.pausedLocked() { // paused: only UseHere (R-MM-3)
		c.mu.Unlock()
		return
	}
	c.connecting = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.connecting = false
		c.mu.Unlock()
	}()

	ctx, cancel := c.requestCtx(config.RequestTimeout)
	defer cancel()
	err := c.messenger.Connect(ctx)
	switch { // success: the Ready event binds the phone and syncs
	case errors.Is(err, domain.ErrSessionCorrupt):
		c.dropCorruptSession()
	case err != nil && ctx.Err() != nil && c.ctx.Err() == nil:
		c.scheduleReconnect() // handshake timed out: try again later
	}
}

// scheduleReconnect retries Connect after a doubling delay (2 s to 60 s).
func (c *Controller) scheduleReconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reconnect != nil || !c.status.Paired || c.loggingOut || c.ctx.Err() != nil || c.pausedLocked() {
		return
	}
	c.backoff = min(max(c.backoff*2, config.ReconnectMinDelay), config.ReconnectMaxDelay)
	c.reconnect = time.AfterFunc(c.backoff, func() {
		c.mu.Lock()
		c.reconnect = nil
		c.mu.Unlock()
		c.goWork(c.connect)
	})
}

func (c *Controller) resetBackoff() {
	c.mu.Lock()
	c.backoff = 0
	c.mu.Unlock()
}

// bindPhone ties the cache (and new outbox items) to the paired phone. A
// different phone wipes the cache before anything else is written (R-CA-9,
// ADR §11.6). It reports whether the session is usable.
func (c *Controller) bindPhone() bool {
	id, err := c.messenger.PairedPhoneID()
	switch {
	case errors.Is(err, domain.ErrSessionCorrupt):
		c.dropCorruptSession()
		return false
	case err != nil:
		return !errors.Is(err, domain.ErrNotPaired)
	}
	c.mu.Lock()
	c.phoneID = id
	c.mu.Unlock()
	if err := c.cache().BindPhone(id); errors.Is(err, cache.ErrPhoneChanged) {
		c.wipeCache(true, false)
		_ = c.cache().BindPhone(id)
		c.notify(listChanged)
	}
	return true
}

// dropCorruptSession deletes a session that cannot be parsed (R-KC-6).
func (c *Controller) dropCorruptSession() {
	c.deleteSession()
	// Unpaired now: close the disk cache (L5) but keep the file. A corrupt
	// session is no wipe trigger, and the same phone re-pairing gets it back.
	c.useUnpairedMemory()
	c.window.Clear()
	c.mu.Lock()
	c.status.Paired, c.status.State, c.status.Cause = false, domain.StateUnpaired, domain.CauseNone
	c.phoneID = ""
	c.mu.Unlock()
	c.notify(statusChanged)
}

// Reconnect implements view.Backend: a user's retry after StateError. It
// cancels a pending backoff and connects now.
func (c *Controller) Reconnect() {
	c.mu.Lock()
	if c.reconnect != nil {
		c.reconnect.Stop()
		c.reconnect = nil
	}
	retry := c.status.Paired && !c.pausedLocked() // paused: "Use here" is the way back
	c.mu.Unlock()
	if retry {
		c.goWork(c.connect)
	}
}
