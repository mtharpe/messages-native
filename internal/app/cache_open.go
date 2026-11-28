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
//   - key ErrNotFound while a file exists: the key is gone, wipe the file;
//   - key ErrCorrupt, or Open ErrCorrupt: shred the key, wipe, start empty;
//   - Open ErrCacheUnavailable (second instance, disk full, I/O): memory.
func (c *Controller) openCache() {
	store, ok := c.tryOpenCache()
	if !ok {
		store = cache.NewMemory()
	}
	c.mu.Lock()
	c.store = store
	c.mu.Unlock()
	c.setBanner(view.BannerCacheMemoryOnly, !ok)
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
		} else if exists && cache.WipeDir(dir) != nil {
			return nil, false
		}
		if key, err = c.deps.CacheKeys.LoadOrCreate(); err != nil {
			return nil, false
		}
	case errors.Is(err, session.ErrCorrupt):
		if key, err = c.shredAndRecreate(dir); err != nil {
			return nil, false
		}
	default:
		return nil, false // never wipe on a transient keychain error
	}
	defer clear(key)

	s, err := c.deps.OpenCache(dir, key)
	if errors.Is(err, cache.ErrCorrupt) {
		s, err = c.reopenFresh(dir)
	}
	if err != nil {
		return nil, false
	}
	return s, true
}

// reopenFresh shreds and wipes a corrupt cache, then opens an empty one.
func (c *Controller) reopenFresh(dir string) (cache.Store, error) {
	key, err := c.shredAndRecreate(dir)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return c.deps.OpenCache(dir, key)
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
	c.mu.Lock()
	c.store = cache.NewMemory()
	c.mu.Unlock()
	c.setBanner(view.BannerCacheMemoryOnly, true)
}

// wipeDir is cache.WipeDir, named for the wipe call sites.
var wipeDir = cache.WipeDir
