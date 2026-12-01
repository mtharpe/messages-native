package app

import (
	"errors"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/session"
)

// Start loads the session and opens the cache synchronously, so Status().Paired
// and the cached list are ready on the UI's first read (ADR §6, §7). It then
// starts the event loop. With a saved session it starts PAUSED and never
// connects: connecting would take the session from the machine in use, and
// only the user's "Use here" may do that (ADR §15.3, R-MM-3). Nothing touches
// the network without a session either.
func (c *Controller) Start() {
	blob, paired := c.loadSession()
	if paired {
		c.openCache()
	} else {
		c.useUnpairedMemory() // no keychain or disk write before consent (L5)
	}
	c.loadCachedList()
	c.loadPending()
	c.markCrashLeftovers()

	c.messenger = c.deps.NewMessenger(blob)
	clear(blob) // best effort, R-PR-2
	c.mu.Lock()
	c.status.Paired = paired
	c.status.State = domain.StateUnpaired
	if paired {
		c.status.State, c.status.Cause = domain.StateActiveElsewhere, domain.CauseStartedPaused
	}
	c.mu.Unlock()

	c.loopDone = make(chan struct{})
	go func() {
		defer close(c.loopDone)
		c.eventLoop()
	}()
	if paired {
		c.goWork(func() { c.bindPhone() }) // local: ties the cache and the outbox to the phone
	}
	c.goWork(c.maintainLater)
	c.goWork(c.idleReleaseLoop)
}

// loadSession applies the delete matrix (ADR §7, R-KC-3): only a corrupt blob
// is deleted here; a keyring error never deletes and never pairs silently.
func (c *Controller) loadSession() (domain.SessionData, bool) {
	blob, err := c.deps.Sessions.Load()
	switch {
	case err == nil:
		return blob, true
	case errors.Is(err, session.ErrNotFound):
	case errors.Is(err, session.ErrCorrupt):
		c.deleteSession() // R-KC-6: re-pair
	case errors.Is(err, session.ErrForeign):
		// Another machine's session (a synced store, a migrated keychain,
		// a backup): never used, never deleted, since a delete could sync
		// back and unpair that machine. This one pairs on its own (R-MM-2).
		c.setBanner(view.BannerForeignSession, true)
	default: // unavailable: this run only, banner (R-KC-2)
		c.setBanner(view.BannerSessionNotSaved, true)
	}
	return nil, false
}

// loadCachedList paints the list from the cache before any network.
func (c *Controller) loadCachedList() {
	convs, err := c.cache().Conversations(config.CacheMaxConversations)
	if err == nil {
		c.window.UpsertConversations(convs)
	}
}

// maintainLater runs cache eviction and compaction after the first paint.
func (c *Controller) maintainLater() {
	select {
	case <-time.After(config.MaintainDelay):
	case <-c.ctx.Done():
		return
	}
	if s := c.cache(); s != nil {
		_ = s.Maintain() // errors surface on the next call (memory mode)
	}
	c.markPainted() // contact photos may be asked of the phone from now (§13.1)
	// Maintenance and the first sync leave freed heap behind; give it back
	// to the OS now instead of waiting for the scavenger (memory budget,
	// ADR §11.7, #16).
	c.deps.ReleaseMemory()
}
