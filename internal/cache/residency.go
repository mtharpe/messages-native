package cache

// Eviction must read every message record to count each conversation, and
// bbolt serves those reads from a shared read-only mmap of cache.db. The
// pages it touches stay resident in the process afterwards, so a full cache
// (128 MB soft cap) kept ~120 MB in PSS at idle with no thread open (#25).
// After maintenance the store drops its mapping and maps the file again: the
// pages leave the process (the kernel may keep them in the page cache, which
// is not charged to us) and only what the UI reads later comes back.

// releaseMapping closes cache.db and reopens it, under the write lock so no
// transaction or cursor holds a page of the old mapping. A failed close keeps
// the store as it was; a failed reopen leaves it closed (memory mode from the
// caller's point of view), as after a compaction.
func (s *boltStore) releaseMapping() (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer recoverPanic("release mapping", &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	if err := s.db.Close(); err != nil {
		return s.reopen(errClass("release mapping", ErrCacheUnavailable))
	}
	s.db = nil
	return s.reopen(nil)
}
