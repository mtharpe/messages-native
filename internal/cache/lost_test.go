package cache

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
)

func failingOpener(string, int, os.FileMode) (*os.File, error) { return nil, os.ErrPermission }

func keyWiped(s *boltStore) bool {
	for _, b := range s.seal.kIdx {
		if b != 0 {
			return false
		}
	}
	return s.seal.aead == nil
}

// assertLost checks a store whose reopen failed: one report, key wiped,
// inert, and the file left intact for the next launch.
func assertLost(t *testing.T, s Store, dir string, key []byte, reports *atomic.Int32, wantMessages int) {
	t.Helper()
	bs := s.(*boltStore)
	if n := reports.Load(); n != 1 {
		t.Fatalf("loss reported %d times, want 1", n)
	}
	if !keyWiped(bs) {
		t.Fatal("index key still in memory after the store was lost")
	}
	if _, err := s.Messages("c", nil, 10); !errors.Is(err, ErrClosed) {
		t.Fatalf("lost store answered %v, want ErrClosed", err)
	}
	if err := s.Maintain(); !errors.Is(err, ErrClosed) || reports.Load() != 1 {
		t.Fatalf("second Maintain: %v, %d reports", err, reports.Load())
	}
	if err := s.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Close of a lost store: %v", err)
	}
	again := openTestStore(t, dir, key)
	page, err := again.Messages("c", nil, 10)
	must(t, err)
	if len(page) != wantMessages {
		t.Fatalf("file after the loss: %d messages, want %d", len(page), wantMessages)
	}
}

func lossCounter(s Store) *atomic.Int32 {
	var n atomic.Int32
	s.OnUnavailable(func() { n.Add(1) })
	return &n
}

func TestFailedReopenAfterReleaseLosesStore(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	reports := lossCounter(s)
	s.(*boltStore).opener = failingOpener
	if err := s.Maintain(); !errors.Is(err, ErrCacheUnavailable) {
		t.Fatalf("Maintain: %v, want ErrCacheUnavailable", err)
	}
	assertLost(t, s, dir, key, reports, 3)
}

func TestFailedReopenAfterCompactionLosesStore(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	must(t, s.DeleteMessage("c", msg("c", 0).ID)) // a compaction is pending
	reports := lossCounter(s)
	s.(*boltStore).opener = failingOpener
	if err := s.Maintain(); !errors.Is(err, ErrCacheUnavailable) {
		t.Fatalf("Maintain: %v, want ErrCacheUnavailable", err)
	}
	assertLost(t, s, dir, key, reports, 2)
}

func TestLossReportedToLateRegistration(t *testing.T) {
	s, err := Open(t.TempDir(), testKey(t))
	must(t, err)
	s.(*boltStore).opener = failingOpener
	_ = s.Maintain()
	reports := lossCounter(s) // registered after the loss: told at once
	if n := reports.Load(); n != 1 {
		t.Fatalf("late registration: %d reports, want 1", n)
	}
	s.(*boltStore).lost.notify()
	if n := reports.Load(); n != 1 {
		t.Fatalf("reported again: %d reports, want 1", n)
	}
}

func TestHealthyMaintainReportsNoLoss(t *testing.T) {
	s := openTestStore(t, t.TempDir(), testKey(t))
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	reports := lossCounter(s)
	must(t, s.Maintain())
	if n := reports.Load(); n != 0 {
		t.Fatalf("healthy Maintain reported a loss %d times", n)
	}
}

func TestCloseWipesKeyWhenDBIsAlreadyGone(t *testing.T) {
	s, err := Open(t.TempDir(), testKey(t))
	must(t, err)
	bs := s.(*boltStore)
	must(t, bs.db.Close())
	bs.db = nil
	if keyWiped(bs) {
		t.Fatal("premise: key wiped before Close")
	}
	if err := s.Close(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Close: %v, want ErrClosed", err)
	}
	if !keyWiped(bs) {
		t.Fatal("Close with no db left the index key in memory")
	}
}

func TestMemoryStoreIgnoresLossCallback(t *testing.T) {
	s := NewMemory()
	reports := lossCounter(s)
	must(t, s.Maintain())
	if reports.Load() != 0 {
		t.Fatal("memory store reported a loss")
	}
}
