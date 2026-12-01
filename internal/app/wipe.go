package app

import (
	"context"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Logout implements view.Backend (ADR §7, R-KC-5, R-CA-7): unpair best effort
// with a timeout, then ALWAYS shred the cache key, wipe the cache, delete the
// session and clear memory, in that order.
func (c *Controller) Logout() {
	c.goWork(func() {
		c.mu.Lock()
		c.loggingOut = true
		c.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), config.UnpairTimeout)
		err := c.messenger.Unpair(ctx)
		cancel()
		c.setBanner(view.BannerUnpairFailed, err != nil)
		c.wipeAll(domain.CauseNone)             // an explicit logout is not a failure
		c.setBanner(view.BannerLoggedOut, true) // the pasted cookies are not revoked (R-GA-8)
		c.mu.Lock()
		c.loggingOut = false
		c.mu.Unlock()
	})
}

// ClearCache implements view.Backend: shred and wipe the cache, keep the
// session; the next sync rebuilds it (ADR §11.6).
func (c *Controller) ClearCache() {
	c.goWork(func() {
		c.wipeCache(c.isPaired(), true) // explicit user purge
		c.mu.Lock()
		id := c.phoneID
		c.mu.Unlock()
		if id != "" {
			_ = c.cache().BindPhone(id)
		}
		c.notify(listChanged, threadChanged(c.openConversation()))
		if c.isReady() {
			c.sync()
		}
	})
}

// wipeAll is the logout and fatal-auth wipe: key, cache, session, memory.
// cause stays on the Unpaired state until the next Connect click: CauseAuth
// after a fatal error ("you were signed out"), CauseNone after a logout.
func (c *Controller) wipeAll(cause domain.ConnCause) {
	c.CancelGaiaPairing()
	c.wipeCache(false, cause == domain.CauseNone) // preserve legacy cache on automatic auth failure
	c.deleteSession()
	c.mu.Lock()
	c.status.Paired, c.status.State, c.status.Cause = false, domain.StateUnpaired, cause
	c.phoneID, c.openConv = "", ""
	c.mu.Unlock()
	c.window.Clear()
	c.notify(statusChanged, listChanged)
}

// wipeCache shreds the key FIRST, then deletes the cache, then opens a fresh
// one (a new key) so the app keeps caching. A failed shred is reported with a
// banner and the wipe still runs (R-CA-7). The RAM window is emptied too.
func (c *Controller) wipeCache(reopen, purgePreserved bool) {
	c.resetAvatars() // first: no photo work started before the wipe writes after it
	if c.afterAvatarReset != nil {
		c.afterAvatarReset() // test seam: a bind between the reset and the wipe
	}
	keyErr := c.deps.CacheKeys.Delete()
	c.setBanner(view.BannerCacheKeyDeleteFailed, keyErr != nil)
	if s := c.cache(); s != nil {
		_ = s.Wipe()
	}
	c.mu.Lock()
	preserveFile := c.status.PreservedCache && !purgePreserved
	wasPreserved := c.status.PreservedCache
	c.mu.Unlock()
	fileRemoved := false
	if !preserveFile {
		if dir, err := c.dir(); err == nil {
			fileRemoved = wipeDir(dir) == nil // also when the store was in memory mode
		}
	}
	if wasPreserved && fileRemoved {
		c.mu.Lock()
		c.status.PreservedCache = false
		c.mu.Unlock()
		c.notify(statusChanged)
	}
	c.window.Clear()
	switch {
	case !reopen:
		c.useUnpairedMemory() // logout leaves no key and no file behind (L5)
	case keyErr == nil:
		c.openCache()
	default:
		c.useMemoryCache() // never seal new data under a key that should be gone
	}
	// Again last: a bind during the wipe (the window still listed the
	// conversations) may have queued work on the old store under the new
	// generation; that work must not show a pre-wipe photo either.
	c.resetAvatars()
	c.loadPending() // the outbox went with the cache
}

func (c *Controller) openConversation() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.openConv
}
