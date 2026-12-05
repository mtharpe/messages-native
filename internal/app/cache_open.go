package app

import (
	"errors"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/session"
)

// openCache opens the encrypted cache, or falls back to memory for this
// launch. The wipe rules (ADR §6 startup sequence, §11.6, security F7/F10):
//   - key unavailable (locked keyring, D-Bus down): memory, file untouched;
//   - key ErrNotFound while a file exists: memory, preserve the file until
//     the user explicitly clears it (pre-M2 keys used an unbound account);
//   - key or Open ErrCorrupt with an existing file: memory, preserve the file
//     because a different bound key makes a restored legacy file look corrupt;
//   - Open ErrCacheUnavailable (second instance, disk full, I/O): memory.
func (c *Controller) openCache() {
	c.swapStore(cache.NewMemory()) // release bbolt's file lock before reopening
	store, ok := c.tryOpenCache()
	if !ok {
		store = cache.NewMemory()
	}
	c.swapStore(store)
	if ok {
		c.mu.Lock()
		wasPreserved := c.status.PreservedCache
		c.status.PreservedCache = false
		c.mu.Unlock()
		if wasPreserved {
			c.notify(statusChanged)
		}
	}
	c.setBanner(view.BannerCacheMemoryOnly, !ok)
}

// swapStore installs next and closes the store it replaces (its file lock,
// fd and mmap). A caller still holding the old store gets ErrClosed, which
// every call site already treats as "skip".
func (c *Controller) swapStore(next cache.Store) {
	c.mu.Lock()
	old := c.store
	c.store = next
	c.mu.Unlock()
	if old != nil {
		_ = old.Close() // ErrClosed after a Wipe is fine
	}
	c.loadPins() // overrides live in the cache: they follow it (ADR §12)
	// Registered outside c.mu: a store already lost calls back at once.
	next.OnUnavailable(func() { c.goWork(func() { c.storeLost(next) }) })
}

func (c *Controller) tryOpenCache() (cache.Store, bool) {
	dir, err := c.dir()
	if err != nil {
		return nil, false
	}
	key, err := c.deps.CacheKeys.Load()
	switch {
	case err == nil:
	case errors.Is(err, session.ErrNotFound):
		if exists, err := cache.Exists(dir); err != nil {
			return nil, false
		} else if exists {
			// A pre-M2 cache may still be decryptable with its old unbound
			// key. Never destroy it or its queued outbox on an automatic path.
			c.markPreservedCache()
			return nil, false
		}
		if key, err = c.deps.CacheKeys.LoadOrCreate(); err != nil {
			return nil, false
		}
	case errors.Is(err, session.ErrCorrupt):
		if exists, existsErr := cache.Exists(dir); existsErr != nil {
			return nil, false
		} else if exists {
			c.markPreservedCache()
			return nil, false
		}
		if key, err = c.shredAndRecreate(dir); err != nil {
			return nil, false
		}
	default:
		return nil, false // never wipe on a transient keychain error
	}
	defer clear(key)

	s, err := c.deps.OpenCache(dir, key)
	if errors.Is(err, cache.ErrCorrupt) {
		// A key mismatch and real file corruption are indistinguishable at
		// this boundary. Preserve both until the user chooses to purge.
		c.markPreservedCache()
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	return s, true
}

func (c *Controller) markPreservedCache() {
	c.mu.Lock()
	wasPreserved := c.status.PreservedCache
	c.status.PreservedCache = true
	c.mu.Unlock()
	if !wasPreserved {
		c.notify(statusChanged)
	}
}

// shredAndRecreate deletes the key first, then the file, then makes a new key.
func (c *Controller) shredAndRecreate(dir string) (session.CacheKey, error) {
	if err := c.deps.CacheKeys.Delete(); err != nil {
		c.setBanner(view.BannerCacheKeyDeleteFailed, true)
		return nil, err
	}
	if err := cache.WipeDir(dir); err != nil {
		return nil, err
	}
	return c.deps.CacheKeys.LoadOrCreate()
}

func (c *Controller) dir() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cacheDir == "" {
		dir := c.deps.CacheDir
		if dir == "" {
			d, err := cache.DefaultDir()
			if err != nil {
				return "", err
			}
			dir = d
		}
		c.cacheDir = dir
	}
	return c.cacheDir, nil
}

// useMemoryCache switches to the in-memory cache for the rest of this launch.
func (c *Controller) useMemoryCache() {
	c.swapStore(cache.NewMemory())
	c.setBanner(view.BannerCacheMemoryOnly, true)
}

// useUnpairedMemory keeps the cache in memory while unpaired: no cache key is
// created in the keychain and no cache file is written before the user
// pairs (consent), and none is left after a logout (security L5). Nothing
// is lost: the disk cache opens on the next pairing. No banner: there is
// nothing the user could have saved.
func (c *Controller) useUnpairedMemory() {
	c.swapStore(cache.NewMemory())
	c.setBanner(view.BannerCacheMemoryOnly, false)
}

// wipeDir is cache.WipeDir, named for the wipe call sites.
var wipeDir = cache.WipeDir
