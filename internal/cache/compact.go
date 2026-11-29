package cache

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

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
func (s *boltStore) Maintain() error {
	if err := s.evict(); err != nil {
		return err
	}
	need, err := s.needsCompaction()
	if err != nil || !need {
		return err
	}
	return s.compact()
}

func (s *boltStore) evict() (err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defer recoverPanic("evict", &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	return txError("evict", s.db.Update(func(tx *bolt.Tx) error {
		views, malformed := s.threadViews(tx)
		plan := planEvictionWith(views, s.limits)
		if plan.empty() && len(malformed) == 0 {
			return nil
		}
		if err := dropMalformed(tx, malformed); err != nil {
			return err
		}
		if err := s.applyEviction(tx, plan); err != nil {
			return err
		}
		if err := s.dropOrphanPins(tx); err != nil {
			return err
		}
		if err := s.dropDanglingIndex(tx); err != nil {
			return err
		}
		return markCompactPending(tx, s.seal)
	}))
}

// threadViews lists conversations and messages from record keys alone: the
// timestamp is in the key, so no message is decrypted. Keys that are not a
// record key (tampering or damage) are returned apart, to be dropped, so a
// short key never reaches a slice expression.
func (s *boltStore) threadViews(tx *bolt.Tx) ([]threadView, map[string][][]byte) {
	malformed := map[string][][]byte{}
	threads := map[string]*threadView{}
	view := func(ck []byte) *threadView {
		t, ok := threads[string(ck)]
		if !ok {
			t = &threadView{convID: string(ck)}
			threads[string(ck)] = t
		}
		return t
	}
	_ = tx.Bucket(bucketConvs).ForEach(func(k, v []byte) error {
		if c, ok := s.openConversation(k, v); ok {
			view(k).lastActivity = c.LastActivity
		}
		return nil
	})
	m := tx.Bucket(bucketMessages)
	_ = m.ForEach(func(ck, _ []byte) error {
		mb := m.Bucket(ck)
		if mb == nil {
			return nil
		}
		t := view(ck)
		return mb.ForEach(func(k, v []byte) error {
			if len(k) != recordKeyLen {
				malformed[string(ck)] = append(malformed[string(ck)], cloneBytes(k))
				return nil
			}
			ts := time.UnixMilli(int64(binary.BigEndian.Uint64(k[:timeKeyLen])))
			t.messages = append(t.messages, messageView{id: string(k), timestamp: ts, size: len(k) + len(v)})
			return nil
		})
	})
	out := make([]threadView, 0, len(threads))
	for _, t := range threads {
		out = append(out, *t)
	}
	return out, malformed
}

func dropMalformed(tx *bolt.Tx, malformed map[string][][]byte) error {
	m := tx.Bucket(bucketMessages)
	for ck, keys := range malformed {
		mb := m.Bucket([]byte(ck))
		if mb == nil {
			continue
		}
		for _, k := range keys {
			if err := mb.Delete(k); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *boltStore) applyEviction(tx *bolt.Tx, plan evictionPlan) error {
	convs, m := tx.Bucket(bucketConvs), tx.Bucket(bucketMessages)
	for _, ck := range plan.conversations {
		if err := convs.Delete([]byte(ck)); err != nil {
			return err
		}
		if m.Bucket([]byte(ck)) != nil {
			if err := m.DeleteBucket([]byte(ck)); err != nil {
				return err
			}
		}
	}
	for ck, keys := range plan.messages {
		mb := m.Bucket([]byte(ck))
		if mb == nil {
			continue
		}
		for _, k := range keys {
			if err := mb.Delete([]byte(k)); err != nil {
				return err
			}
		}
	}
	return nil
}

// dropDanglingIndex removes index entries whose message was evicted.
func (s *boltStore) dropDanglingIndex(tx *bolt.Tx) error {
	idx, m := tx.Bucket(bucketMsgIndex), tx.Bucket(bucketMessages)
	var dangling [][]byte
	_ = idx.ForEach(func(k, v []byte) error {
		target, err := s.seal.open(bucketMsgIndex, k, v)
		if err != nil || len(target) != convKeyLen+recordKeyLen {
			dangling = append(dangling, cloneBytes(k))
			return nil
		}
		mb := m.Bucket(target[:convKeyLen])
		if mb == nil || mb.Get(target[convKeyLen:]) == nil {
			dangling = append(dangling, cloneBytes(k))
		}
		return nil
	})
	for _, k := range dangling {
		if err := idx.Delete(k); err != nil {
			return err
		}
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
	if err := s.db.Close(); err != nil {
		_ = os.Remove(tmp)
		return s.reopen(errClass("compact", ErrCacheUnavailable))
	}
	s.db = nil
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

// reopen reopens cache.db after a compaction attempt and returns cause. If
// the file cannot be reopened, the store stays closed (memory mode from the
// caller's point of view) and the reopen error wins.
func (s *boltStore) reopen(cause error) error {
	if s.db != nil {
		return cause
	}
	db, err := openBolt(s.path, openNoFollow)
	if err != nil {
		return err
	}
	s.db = db
	return cause
}
