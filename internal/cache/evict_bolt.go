package cache

import (
	"bytes"
	"slices"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Streamed eviction for the bbolt store (ADR §11.4). It reads counts and
// sizes with cursors, allocating nothing per message, and decrypts only the
// records it evicts (to delete their index entries). The planner used by the
// memory store would build a view of every message: 400k at the caps, which
// cost hundreds of MB of garbage on a full cache (#16).

// Per-message bytes on disk beyond the record's key and value: bbolt's leaf
// element header for the record, plus its index entry (key, sealed value,
// header). The value is a padded convKey ‖ recordKey, sealed.
const (
	leafHeaderBytes = 16
	gcmTagBytes     = 16
	indexEntryBytes = msgIdxLen + nonceLen + (convKeyLen+recordKeyLen)/padBlock*padBlock + padBlock + gcmTagBytes + leafHeaderBytes
	messageOverhead = leafHeaderBytes + indexEntryBytes
)

type threadStat struct {
	ck    []byte
	last  time.Time
	count int
	bytes int
}

func (s *boltStore) evict(limit caps) (err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defer recoverPanic("evict", &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	return txError("evict", s.db.Update(func(tx *bolt.Tx) error {
		// Photos go before messages (§13.4): orphans, then the oldest.
		avatarsDropped, err := s.evictAvatars(tx)
		if err != nil {
			return err
		}
		stats, malformed := s.threadStats(tx)
		evicted, err := s.evictTx(tx, stats, s.inRealBytes(tx, stats, limit))
		if err != nil {
			return err
		}
		if evicted { // conversations may have gone: their photos are orphans now
			if _, err := s.evictAvatars(tx); err != nil {
				return err
			}
		}
		if !evicted && !avatarsDropped && len(malformed) == 0 {
			return nil
		}
		if err := dropMalformed(tx, malformed); err != nil {
			return err
		}
		if s.sweepIndex { // rare: an evicted record did not open
			if err := s.dropDanglingIndex(tx); err != nil {
				return err
			}
			s.sweepIndex = false
		}
		if err := s.dropOrphanPins(tx); err != nil {
			return err
		}
		return markCompactPending(tx, s.seal)
	}))
}

// threadStats counts each conversation's messages and their bytes on disk.
// Keys that are not record keys are returned apart, to be dropped.
func (s *boltStore) threadStats(tx *bolt.Tx) ([]*threadStat, map[string][][]byte) {
	malformed := map[string][][]byte{}
	byKey := map[string]*threadStat{}
	stat := func(ck []byte) *threadStat {
		t, ok := byKey[string(ck)]
		if !ok {
			t = &threadStat{ck: cloneBytes(ck)}
			byKey[string(ck)] = t
		}
		return t
	}
	_ = tx.Bucket(bucketConvs).ForEach(func(k, v []byte) error {
		if c, ok := s.openConversation(k, v); ok {
			stat(k).last = c.LastActivity
		}
		return nil
	})
	m := tx.Bucket(bucketMessages)
	_ = m.ForEach(func(ck, _ []byte) error {
		mb := m.Bucket(ck)
		if mb == nil {
			return nil
		}
		t := stat(ck)
		c := mb.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			if len(k) != recordKeyLen {
				malformed[string(ck)] = append(malformed[string(ck)], cloneBytes(k))
				continue
			}
			t.count++
			t.bytes += len(k) + len(v) + messageOverhead
		}
		return nil
	})
	out := make([]*threadStat, 0, len(byKey))
	for _, t := range byKey {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *threadStat) int { // most recent first
		if c := b.last.Compare(a.last); c != 0 {
			return c
		}
		return bytes.Compare(a.ck, b.ck)
	})
	return out, malformed
}

// evictTx applies the caps: whole conversations beyond the cap, the oldest
// messages beyond each conversation's cap, then the oldest messages of the
// least recently active conversations while over the size cap. Each trims to
// the target below the cap (headroom), so it does not run again at once.
// It returns whether anything was evicted. Sizes are per-message estimates;
// limit.bytes has already been converted to estimate units (inRealBytes).
func (s *boltStore) evictTx(tx *bolt.Tx, stats []*threadStat, limit caps) (bool, error) {
	keep, evicted := limit.target(), false
	if len(stats) > limit.conversations {
		for _, t := range stats[keep.conversations:] {
			if err := s.dropThread(tx, t); err != nil {
				return false, err
			}
		}
		stats, evicted = stats[:keep.conversations], true
	}
	total := 0
	for _, t := range stats {
		if t.count > limit.perConversation {
			if _, err := s.dropOldest(tx, t, t.count-keep.perConversation, 0); err != nil {
				return false, err
			}
			evicted = true
		}
		total += t.bytes
	}
	if total <= limit.bytes {
		return evicted, nil
	}
	for i := len(stats) - 1; i >= 0 && total > keep.bytes; i-- {
		freed, err := s.dropOldest(tx, stats[i], stats[i].count, total-keep.bytes)
		if err != nil {
			return false, err
		}
		total -= freed
	}
	return true, nil
}

// inRealBytes converts the byte cap to the per-message estimate's units, by
// the ratio of the bytes bbolt really uses for the data (in-use bytes from its
// page statistics, measured before any deletion) to the estimate. The soft
// cap then holds for the live data, whatever the estimate misses. In-use, not
// allocated: before compaction pages are about half full, so allocated pages
// would overstate the data twofold. The compacted file adds page slack plus
// at most one bbolt allocation step (AllocSize, 16 MB, sparse until written).
func (s *boltStore) inRealBytes(tx *bolt.Tx, stats []*threadStat, limit caps) caps {
	// bbolt's in-use bytes never exceed the file's high-water mark. When even
	// that fits under the cap, the cap is reached only if the estimate is
	// over it, so the conversion changes no decision: skip the page walk
	// that Stats does over every bucket (#25).
	if tx.Size() <= int64(limit.bytes) {
		return limit
	}
	return scaleToReal(limit, estimatedBytes(stats), realInuseBytes(tx))
}

func estimatedBytes(stats []*threadStat) int {
	total := 0
	for _, t := range stats {
		total += t.bytes
	}
	return total
}

// realInuseBytes walks every page of the data buckets (Stats includes nested
// buckets). A variable so a test can prove when the walk is skipped.
var realInuseBytes = func(tx *bolt.Tx) int {
	real := 0
	for _, name := range dataBuckets {
		st := tx.Bucket(name).Stats()
		real += st.LeafInuse + st.BranchInuse
	}
	return real
}

// scaleToReal scales the byte cap by estimated/real when the data uses more
// than the estimate.
func scaleToReal(limit caps, estimated, real int) caps {
	if estimated == 0 || real <= estimated {
		return limit
	}
	limit.bytes = int(int64(limit.bytes) * int64(estimated) / int64(real))
	return limit
}

// dropOldest deletes up to count oldest messages of a conversation, stopping
// early once bytesWanted (> 0) are freed. It returns the bytes freed.
func (s *boltStore) dropOldest(tx *bolt.Tx, t *threadStat, count, bytesWanted int) (int, error) {
	mb := tx.Bucket(bucketMessages).Bucket(t.ck)
	if mb == nil || count <= 0 {
		return 0, nil
	}
	var keys, indexKeys [][]byte
	freed := 0
	c := mb.Cursor()
	for k, v := c.First(); k != nil && len(keys) < count; k, v = c.Next() {
		if len(k) != recordKeyLen {
			continue
		}
		if m, ok := s.openMessage(t.ck, k, v); ok {
			indexKeys = append(indexKeys, s.msgIndexKey(m.ConvID, m.ID))
		} else {
			s.sweepIndex = true // its index entry cannot be derived
		}
		keys = append(keys, cloneBytes(k))
		freed += len(k) + len(v) + messageOverhead
		if bytesWanted > 0 && freed >= bytesWanted {
			break
		}
	}
	idx := tx.Bucket(bucketMsgIndex)
	for _, k := range keys {
		if err := mb.Delete(k); err != nil {
			return 0, err
		}
	}
	for _, k := range indexKeys {
		if err := idx.Delete(k); err != nil {
			return 0, err
		}
	}
	t.count -= len(keys)
	t.bytes -= freed
	return freed, nil
}

// dropThread removes a whole conversation: its messages (and index entries),
// its bucket and its record.
func (s *boltStore) dropThread(tx *bolt.Tx, t *threadStat) error {
	if _, err := s.dropOldest(tx, t, t.count, 0); err != nil {
		return err
	}
	m := tx.Bucket(bucketMessages)
	if m.Bucket(t.ck) != nil {
		if err := m.DeleteBucket(t.ck); err != nil {
			return err
		}
	}
	return tx.Bucket(bucketConvs).Delete(t.ck)
}

// dropMalformed deletes keys of message buckets that are not record keys
// (tampering or damage), so nothing ever slices them.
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

// dropDanglingIndex removes index entries whose record is gone. It decrypts
// the whole index, so it runs only after an eviction met a record it could
// not open (whose index key cannot be derived); normally dropOldest deletes
// each evicted record's entry directly.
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
