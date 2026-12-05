package app

import (
	"sync"
	"sync/atomic"
	"testing"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
)

// losableStore stands in for a disk store whose reopen failed after
// maintenance: lose calls back like the bbolt store does (#37).
type losableStore struct {
	cache.Store
	mu     sync.Mutex
	fn     func()
	closed atomic.Bool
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
