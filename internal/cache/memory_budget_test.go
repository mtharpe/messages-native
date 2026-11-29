package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// TestMaintainMemoryBudget measures a full cache (#16): heap growth during
// Maintain and the file size after it. It is slow, so it runs only with
// CACHE_BUDGET=1 (see docs/benchmarks.md for the app-level numbers).
func TestMaintainMemoryBudget(t *testing.T) {
	if os.Getenv("CACHE_BUDGET") == "" {
		t.Skip("set CACHE_BUDGET=1 to run")
	}
	dir := t.TempDir()
	s, err := Open(dir, testKey(t))
	must(t, err)
	defer s.Close()
	convs, perConv := config.CacheMaxConversations, config.CacheMaxMessagesPerConversation
	text := fmt.Sprintf("%0*d", 160, 0) // roughly the fixture's message size
	for c := range convs {
		id := fmt.Sprintf("conv-%03d", c)
		must(t, s.UpsertConversations([]domain.Conversation{{ID: id, LastActivity: base.Add(time.Duration(c) * time.Minute)}}))
		batch := make([]domain.Message, 0, perConv)
		for m := range perConv {
			batch = append(batch, domain.Message{ID: fmt.Sprintf("%s-%04d", id, m), Text: text, Timestamp: base.Add(time.Duration(m) * time.Second)})
		}
		must(t, s.UpsertMessages(id, batch))
	}
	// One more conversation forces eviction of the oldest, as in real use.
	must(t, s.UpsertConversations([]domain.Conversation{{ID: "newest", LastActivity: base.Add(24 * time.Hour)}}))

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	must(t, s.Maintain())
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	info, err := os.Stat(filepath.Join(dir, config.CacheFileName))
	must(t, err)
	t.Logf("first Maintain (big trim): %v, allocated %d MB, heap in use after %d MB (before %d MB), file %d MB (cap %d MB)",
		took, (after.TotalAlloc-before.TotalAlloc)>>20, after.HeapInuse>>20, before.HeapInuse>>20,
		info.Size()>>20, config.CacheSoftCapBytes>>20)
	live := 0
	_ = s.(*boltStore).db.View(func(tx *bolt.Tx) error {
		for _, name := range dataBuckets {
			st := tx.Bucket(name).Stats()
			live += st.LeafInuse + st.BranchInuse
		}
		return nil
	})
	t.Logf("file %d bytes, live data %d bytes", info.Size(), live)
	if live > config.CacheSoftCapBytes {
		t.Errorf("live data %d MB after Maintain, over the %d MB soft cap", live>>20, config.CacheSoftCapBytes>>20)
	}
	if slack := info.Size() - int64(config.CacheSoftCapBytes); slack > int64(s.(*boltStore).db.AllocSize) {
		t.Errorf("cache.db %d MB: more than one allocation step over the cap", info.Size()>>20)
	}

	// Steady state: a full cache under its caps gets a few new messages, as in
	// daily use. Maintain must then be cheap: nothing to evict or compact.
	more := make([]domain.Message, 0, 100)
	for m := range 100 {
		more = append(more, domain.Message{ID: fmt.Sprintf("new-%03d", m), Text: text, Timestamp: base.Add(48 * time.Hour).Add(time.Duration(m) * time.Second)})
	}
	must(t, s.UpsertMessages("newest", more))
	runtime.GC()
	runtime.ReadMemStats(&before)
	must(t, s.Maintain())
	runtime.ReadMemStats(&after)
	steady := (after.TotalAlloc - before.TotalAlloc) >> 20
	t.Logf("steady-state Maintain: allocated %d MB", steady)
	if steady > steadyMaintainBudgetMB {
		t.Errorf("steady-state Maintain allocated %d MB, budget %d MB", steady, steadyMaintainBudgetMB)
	}
}

// steadyMaintainBudgetMB bounds a Maintain with nothing to evict on a full
// cache: reading counts and sizes only.
const steadyMaintainBudgetMB = 32
