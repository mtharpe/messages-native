package cache

import (
	"os"
	"testing"

	"messages-native/internal/domain"
)

// R-CA-5: the memory store writes nothing to disk.
func TestMemoryStoreWritesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home+"/cache")
	t.Setenv("TMPDIR", home+"/tmp")
	s := NewMemory()
	must(t, s.UpsertConversations([]domain.Conversation{conv("a", 1)}))
	must(t, s.UpsertMessages("a", msgs("a", 600))) // crosses the eviction write count
	must(t, s.EnqueueOutbox(outboxItem(1)))
	must(t, s.Maintain())
	must(t, s.Wipe())
	entries, err := os.ReadDir(home)
	must(t, err)
	if len(entries) != 0 {
		t.Fatalf("memory store wrote %v", entries)
	}
}
