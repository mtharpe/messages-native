package cache

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"

	bolt "go.etcd.io/bbolt"
)

const (
	// compactFreeRatio: compact when more than this share of the file is free pages.
	compactFreeRatio = 0.5
	// compactTxMaxSize bounds each copy transaction (0 would copy in one go).
	compactTxMaxSize = 4 << 20
	compactNameBytes = 8
)

// Maintain evicts over the caps, then compacts if a deletion left old
// ciphertext in free pages (R-CA-8) or the file is mostly free space.
// Either way it ends with a fresh mapping of the file, so the pages eviction
// read do not stay resident (residency.go, #25).
func (s *boltStore) Maintain() error {
	defer s.lost.notify() // outside every lock: the owner may Close us
	if err := s.evict(s.limits); err != nil {
		return err
	}
	need, err := s.needsCompaction()
	if err != nil {
		return err
	}
	if !need {
		return s.releaseMapping()
	}
	if err := s.compact(); err != nil { // success reopens: a fresh mapping
		_ = s.releaseMapping() // a copy that failed early left the old one
		return err
	}
	return nil
}

func (s *boltStore) needsCompaction() (need bool, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defer recoverPanic("compact check", &err, s.markCheckPending)
	if s.db == nil {
		return false, ErrClosed
	}
	if s.compactFailed.Load() {
		return false, nil // retried at the next launch; the flag is still set
	}
	err = s.db.View(func(tx *bolt.Tx) error {
		free := int64(s.db.Stats().FreePageN) * int64(s.db.Info().PageSize)
		need = compactPending(tx, s.seal) || float64(free) > compactFreeRatio*float64(tx.Size())
		return nil
	})
	return need, txError("compact check", err)
}

// compact copies the live data into a temp file in the same directory,
// clears the pending flag there, then renames it over cache.db. The old file
// with its free pages is gone once the rename is durable. A failure before
// the rename leaves the original untouched, and the flag set for next time.
func (s *boltStore) compact() (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() { // runs after recoverPanic, so a panic also backs off
		if err != nil {
			s.compactFailed.Store(true)
		}
	}()
	defer recoverPanic("compact", &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	tmp, err := s.writeCompacted()
	if err != nil {
		return errClass("compact", ErrCacheUnavailable)
	}
	closeErr := s.db.Close()
	s.db = nil // closed even on error: bbolt unmaps and unlocks first
	if closeErr != nil {
		_ = os.Remove(tmp)
		return s.reopen(errClass("compact", ErrCacheUnavailable))
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return s.reopen(errClass("compact", ErrCacheUnavailable))
	}
	_ = syncDir(s.dir)
	return s.reopen(nil)
}

func (s *boltStore) writeCompacted() (string, error) {
	name := make([]byte, compactNameBytes)
	if _, err := rand.Read(name); err != nil {
		return "", err
	}
	tmp := filepath.Join(s.dir, compactPrefix+hex.EncodeToString(name))
	dst, err := bolt.Open(tmp, fileMode, &bolt.Options{OpenFile: openNewNoFollow})
	if err != nil {
		return "", err
	}
	err = bolt.Compact(dst, s.db, compactTxMaxSize)
	if err == nil {
		err = dst.Update(func(tx *bolt.Tx) error { return clearCompactPending(tx, s.seal) })
	}
	// bbolt fsyncs every commit, so the copy is durable once Close returns.
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// reopen reopens cache.db after the old handle was closed and returns cause.
// If the file cannot be reopened the store is lost for this launch: its key
// is wiped at once, every later call returns ErrClosed, and Maintain tells
// the owner (OnUnavailable) so it can fall back to memory. The file is left
// as it is, and the reopen error wins.
func (s *boltStore) reopen(cause error) error {
	if s.db != nil {
		return cause
	}
	db, err := openBolt(s.path, s.opener)
	if err != nil {
		s.seal.destroy()
		s.lost.markLost()
		return err
	}
	s.db = db
	return cause
}
