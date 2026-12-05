package cache

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/domain"
)

const (
	residencyConvs        = 20
	residencyPerConv      = 600
	residencyTextBytes    = 1024
	residencyMinFileBytes = 8 << 20
	// After a walk most of the file is resident; after the release only the
	// meta pages and what a read touches come back.
	residencyWalkedShare   = 0.5
	residencyReleasedShare = 0.05
)

// seedResidencyCache writes a cache of several MB, then reopens it, so the
// test starts from a fresh mapping like a launch does.
func seedResidencyCache(t *testing.T) (*boltStore, string) {
	t.Helper()
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	text := strings.Repeat("x", residencyTextBytes)
	for c := range residencyConvs {
		id := fmt.Sprintf("c%02d", c)
		must(t, s.UpsertConversations([]domain.Conversation{conv(id, c)}))
		batch := msgs(id, residencyPerConv)
		for i := range batch {
			batch[i].Text = text
		}
		must(t, s.UpsertMessages(id, batch))
	}
	must(t, s.Close())
	s = openTestStore(t, dir, key)
	path, err := filepath.EvalSymlinks(cacheFile(dir))
	must(t, err)
	if st, err := os.Stat(path); err != nil || st.Size() < residencyMinFileBytes {
		t.Fatalf("seeded cache too small to measure: %v %v", st, err)
	}
	return s.(*boltStore), path
}

// mappedKB sums the resident kB of this process's mappings of path.
func mappedKB(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open("/proc/self/smaps")
	if err != nil {
		t.Skipf("no /proc/self/smaps: %v", err)
	}
	defer f.Close()
	total, inside := 0, false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 {
			continue
		}
		if strings.Contains(fields[0], "-") && len(fields) >= 5 { // a mapping header
			inside = len(fields) >= 6 && strings.Join(fields[5:], " ") == path
			continue
		}
		if inside && fields[0] == "Rss:" && len(fields) >= 2 {
			kb, err := strconv.Atoi(fields[1])
			must(t, err)
			total += kb
		}
	}
	must(t, sc.Err())
	return total
}

func fileKB(t *testing.T, path string) int {
	t.Helper()
	st, err := os.Stat(path)
	must(t, err)
	return int(st.Size() / 1024)
}

// The #25 root cause: eviction's walk leaves the whole file resident.
func TestEvictionWalkMakesCacheResident(t *testing.T) {
	s, path := seedResidencyCache(t)
	before := mappedKB(t, path)
	must(t, s.evict(s.limits))
	walked := mappedKB(t, path)
	t.Logf("cache.db %d kB: mapping Rss %d kB after open, %d kB after the eviction walk", fileKB(t, path), before, walked)
	if float64(walked) < residencyWalkedShare*float64(fileKB(t, path)) {
		t.Fatalf("walk left only %d of %d kB resident: the residency premise no longer holds", walked, fileKB(t, path))
	}
	must(t, s.releaseMapping())
	released := mappedKB(t, path)
	t.Logf("mapping Rss %d kB after releaseMapping", released)
	if float64(released) > residencyReleasedShare*float64(fileKB(t, path)) {
		t.Fatalf("release left %d of %d kB resident", released, fileKB(t, path))
	}
}

func TestMaintainLeavesCacheMappingCold(t *testing.T) {
	s, path := seedResidencyCache(t)
	must(t, s.Maintain())
	after := mappedKB(t, path)
	t.Logf("cache.db %d kB: mapping Rss %d kB after Maintain", fileKB(t, path), after)
	if float64(after) > residencyReleasedShare*float64(fileKB(t, path)) {
		t.Fatalf("Maintain left %d of %d kB of cache.db resident", after, fileKB(t, path))
	}
	page, err := s.Messages("c00", nil, 10) // the store still works on the new mapping
	must(t, err)
	if len(page) != 10 {
		t.Fatalf("after Maintain: %d messages, want 10", len(page))
	}
}

func TestMaintainAfterCompactionLeavesMappingCold(t *testing.T) {
	s, path := seedResidencyCache(t)
	must(t, s.DeleteMessage("c00", msg("c00", 0).ID)) // marks a compaction pending
	must(t, s.Maintain())
	need, err := s.needsCompaction()
	must(t, err)
	if need {
		t.Fatal("compaction did not run")
	}
	if after := mappedKB(t, path); float64(after) > residencyReleasedShare*float64(fileKB(t, path)) {
		t.Fatalf("Maintain with compaction left %d of %d kB resident", after, fileKB(t, path))
	}
}

func TestRealBytesSkipsPageWalkUnderCap(t *testing.T) {
	s, _ := seedResidencyCache(t)
	must(t, s.db.View(func(tx *bolt.Tx) error {
		stats, _ := s.threadStats(tx)
		limit := caps{conversations: 1, perConversation: 1, bytes: int(tx.Size())}
		if got := s.inRealBytes(tx, stats, limit); got != limit {
			t.Fatalf("file fits the cap: got %+v, want the cap unchanged", got)
		}
		return nil
	}))
}
