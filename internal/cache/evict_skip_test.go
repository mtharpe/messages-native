package cache

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/domain"
)

const (
	skipConvs     = 8
	skipPerConv   = 120
	skipTextBytes = 700
)

func seedSkipStore(t *testing.T) *boltStore {
	t.Helper()
	s := openTestStore(t, t.TempDir(), testKey(t))
	text := strings.Repeat("y", skipTextBytes)
	for c := range skipConvs {
		id := fmt.Sprintf("s%02d", c)
		must(t, s.UpsertConversations([]domain.Conversation{conv(id, c)}))
		batch := msgs(id, skipPerConv)
		for i := range batch {
			batch[i].Text = text
		}
		must(t, s.UpsertMessages(id, batch))
	}
	return s.(*boltStore)
}

// countWalks makes realInuseBytes count its page walks for this test.
func countWalks(t *testing.T) (walks *int, full func(*bolt.Tx) int) {
	t.Helper()
	orig := realInuseBytes
	n := 0
	realInuseBytes = func(tx *bolt.Tx) int { n++; return orig(tx) }
	t.Cleanup(func() { realInuseBytes = orig })
	return &n, orig
}

func TestRealBytesWalksOnlyWhenTheFileExceedsTheCap(t *testing.T) {
	s := seedSkipStore(t)
	walks, _ := countWalks(t)
	must(t, s.db.View(func(tx *bolt.Tx) error {
		stats, _ := s.threadStats(tx)
		atCap := caps{conversations: 1, perConversation: 1, bytes: int(tx.Size())}
		if got := s.inRealBytes(tx, stats, atCap); got != atCap || *walks != 0 {
			t.Fatalf("file fits the cap: got %+v after %d walks, want the cap unchanged and no walk", got, *walks)
		}
		over := atCap
		over.bytes--
		s.inRealBytes(tx, stats, over)
		if *walks != 1 {
			t.Fatalf("file over the cap: %d walks, want 1", *walks)
		}
		return nil
	}))
}

// survivors applies the caps in a write transaction that is rolled back and
// returns what each conversation keeps.
func survivors(t *testing.T, s *boltStore, limitFor func(*bolt.Tx, []*threadStat) caps) map[string]int {
	t.Helper()
	tx, err := s.db.Begin(true)
	must(t, err)
	defer func() { _ = tx.Rollback() }()
	stats, _ := s.threadStats(tx)
	if _, err := s.evictTx(tx, stats, limitFor(tx, stats)); err != nil {
		t.Fatal(err)
	}
	after, _ := s.threadStats(tx)
	out := map[string]int{}
	for _, st := range after {
		out[string(st.ck)] = st.count
	}
	return out
}

// The skip is only allowed because it changes no decision: compare it with
// the full conversion on caps that do evict, the file fitting the byte cap.
func TestRealBytesSkipKeepsEvictionDecisions(t *testing.T) {
	s := seedSkipStore(t)
	walks, full := countWalks(t)
	var size, estimated, real int
	must(t, s.db.View(func(tx *bolt.Tx) error {
		stats, _ := s.threadStats(tx)
		size, estimated, real = int(tx.Size()), estimatedBytes(stats), full(tx)
		return nil
	}))
	t.Logf("file %d B, estimate %d B, in use %d B", size, estimated, real)
	cases := []caps{
		{conversations: skipConvs, perConversation: skipPerConv, bytes: size},
		{conversations: 3, perConversation: skipPerConv, bytes: size},
		{conversations: skipConvs, perConversation: 50, bytes: size},
		{conversations: 5, perConversation: 80, bytes: 2 * size},
		{conversations: 6, perConversation: 100, bytes: size},
	}
	for _, limit := range cases {
		skipped := survivors(t, s, func(tx *bolt.Tx, st []*threadStat) caps { return s.inRealBytes(tx, st, limit) })
		walked := survivors(t, s, func(tx *bolt.Tx, st []*threadStat) caps {
			return scaleToReal(limit, estimatedBytes(st), full(tx))
		})
		if !maps.Equal(skipped, walked) {
			t.Fatalf("caps %+v: skip kept %v, full conversion kept %v", limit, skipped, walked)
		}
	}
	if *walks != 0 {
		t.Fatalf("%d page walks with the file under every cap, want 0", *walks)
	}
}
