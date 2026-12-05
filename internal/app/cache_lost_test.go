package app

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/config"
)

// losableStore stands in for a disk store whose reopen failed after
// maintenance: lose calls back like the bbolt store does (#37).
type losableStore struct {
	cache.Store
	mu      sync.Mutex
	fn      func()
	onClose func() // runs once, inside the first Close
	closed  atomic.Bool
}

func (s *losableStore) OnUnavailable(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fn = fn
}

func (s *losableStore) lose() {
	s.mu.Lock()
	fn := s.fn
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (s *losableStore) Close() error {
	s.closed.Store(true)
	s.mu.Lock()
	hook := s.onClose
	s.onClose = nil
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return s.Store.Close()
}

func pairedOnLosableDisk(t *testing.T) (*Controller, *losableStore) {
	t.Helper()
	h := newHarness(t)
	h.wrapStore = func(s cache.Store) cache.Store { return &losableStore{Store: s} }
	c := h.start()
	h.pair()
	eventually(t, "disk store installed", func() bool {
		_, ok := c.cache().(*losableStore)
		return ok
	})
	return c, c.cache().(*losableStore)
}

func TestLostDiskCacheFallsBackToMemoryWithBanner(t *testing.T) {
	c, disk := pairedOnLosableDisk(t)
	if c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("memory banner before any failure")
	}
	disk.lose()
	eventually(t, "memory store and banner", func() bool {
		_, onDisk := c.cache().(*losableStore)
		return !onDisk && c.Status().HasBanner(view.BannerCacheMemoryOnly)
	})
	if !disk.closed.Load() {
		t.Fatal("the lost store was not closed (its key would stay in memory)")
	}
	if _, err := c.cache().Conversations(10); err != nil {
		t.Fatalf("memory fallback does not work: %v", err)
	}
}

func TestLossOfAReplacedStoreIsIgnored(t *testing.T) {
	c, disk := pairedOnLosableDisk(t)
	c.useUnpairedMemory() // a logout replaced the disk store, no banner
	replaced := c.cache()
	c.storeLost(disk) // a late report from the old store
	if c.cache() != replaced {
		t.Fatal("a late loss report replaced the current store")
	}
	if c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("a late loss report raised the memory banner")
	}
}

// A logout landing between storeLost's swap and its banner must win: no
// stale memory-only banner over the unpaired state (security low #2).
func TestLossRacingALogoutLeavesNoStaleBanner(t *testing.T) {
	c, disk := pairedOnLosableDisk(t)
	var loggedOut cache.Store
	disk.mu.Lock()
	disk.onClose = func() { // storeLost closes the lost store after its swap
		c.useUnpairedMemory()
		loggedOut = c.cache()
	}
	disk.mu.Unlock()
	c.storeLost(disk)
	if loggedOut == nil || c.cache() != loggedOut {
		t.Fatal("the logout's store is not the current one")
	}
	if c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("stale memory-only banner after a logout replaced the fallback")
	}
}

// A loss reported once Close has started is dropped: no work after Close.
func TestLossAfterCloseIsIgnored(t *testing.T) {
	c, disk := pairedOnLosableDisk(t)
	must(t, c.Close())
	before := c.cache()
	disk.lose()
	if c.cache() != before || c.Status().HasBanner(view.BannerCacheMemoryOnly) {
		t.Fatal("a loss reported after Close changed the store or the banner")
	}
}

// End to end with a real bbolt store: cache.db is replaced by a symlink, so
// the reopen at the end of Maintain is refused (no-follow), the store is
// lost, and the Controller falls back to memory with the banner.
func TestRealBoltLossFallsBackToMemory(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	eventually(t, "disk store installed", func() bool {
		_, ok := c.cache().(loggingStore)
		return ok
	})
	disk := c.cache()
	path := filepath.Join(h.dir, config.CacheFileName)
	moved := path + ".moved"
	must(t, os.Rename(path, moved))
	must(t, os.Symlink(moved, path))
	if err := disk.Maintain(); !errors.Is(err, cache.ErrCacheUnavailable) {
		t.Fatalf("Maintain after the file was swapped for a symlink: %v", err)
	}
	eventually(t, "memory store and banner", func() bool {
		_, onDisk := c.cache().(loggingStore)
		return !onDisk && c.Status().HasBanner(view.BannerCacheMemoryOnly)
	})
	if _, err := disk.Conversations(10); !errors.Is(err, cache.ErrClosed) {
		t.Fatalf("the lost store still answers: %v", err)
	}
	if _, err := c.cache().Conversations(10); err != nil {
		t.Fatalf("memory fallback does not work: %v", err)
	}
}
