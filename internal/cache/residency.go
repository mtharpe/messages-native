package cache

// Eviction must read every message record to count each conversation, and
// bbolt serves those reads from a shared read-only mmap of cache.db. The
// pages it touches stay resident in the process afterwards, so a full cache
// (128 MB soft cap) kept ~120 MB in PSS at idle with no thread open (#25).
// After maintenance the store drops its mapping and maps the file again: the
// pages leave the process (the kernel may keep them in the page cache, which
// is not charged to us) and only what the UI reads later comes back.

// releaseMapping closes cache.db and reopens it, under the write lock so no
// transaction or cursor holds a page of the old mapping. bbolt 1.4 unmaps
// the file and drops its lock even when Close returns an error, so the old
// handle is never used again either way. A failed reopen loses the store for
// this launch (reopen, lost.go).
func (s *boltStore) releaseMapping() (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer recoverPanic("release mapping", &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	closeErr := s.db.Close()
	s.db = nil // closed even on error (bbolt DB.close)
	if closeErr != nil {
		return s.reopen(errClass("release mapping", ErrCacheUnavailable))
	}
	return s.reopen(nil)
}
