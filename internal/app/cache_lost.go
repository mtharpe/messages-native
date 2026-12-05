package app

import (
	"messages-native/internal/app/view"
	"messages-native/internal/cache"
)

// storeLost runs when the disk cache stopped working mid-launch (cache.db
// could not be reopened after maintenance, #37): the store's key is already
// wiped and every call on it returns ErrClosed. Like a failed open, the rest
// of the launch runs in memory under the memory-only banner, and the file
// stays as it is for the next launch. A store that was already replaced (a
// wipe, a re-pair) is left alone: only the current one is swapped.
func (c *Controller) storeLost(lost cache.Store) {
	next := cache.NewMemory()
	c.mu.Lock()
	if c.store != lost { // checked and swapped under one lock
		c.mu.Unlock()
		return
	}
	c.store = next
	c.mu.Unlock()
	_ = lost.Close() // wipes what is left of its key; ErrClosed is expected
	c.loadPins()
	c.setBanner(view.BannerCacheMemoryOnly, true)
}
