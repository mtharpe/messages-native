package cache

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"

	"messages-native/internal/config"
)

// Bucket names (docs/architecture.md §11.3). Message buckets are nested in
// bucketMessages, one per conversation record key.
var (
	bucketMeta     = []byte("meta")
	bucketConvs    = []byte("convs")
	bucketMessages = []byte("m")
	bucketMsgIndex = []byte("midx")
	bucketOutbox   = []byte("outbox")
	// bucketAvatars is in avatars.go.
	dataBuckets = [][]byte{bucketConvs, bucketMessages, bucketMsgIndex, bucketOutbox, bucketAvatars}
)

// boltStore is the encrypted bbolt Store. mu guards db: operations hold the
// read lock (bbolt serialises its own transactions); compaction, Close and
// Wipe hold the write lock because they swap or drop the file.
type boltStore struct {
	mu   sync.RWMutex
	db   *bolt.DB
	dir  string
	path string
	seal *sealer
	// limits are the eviction caps; tests lower them.
	limits caps

	writes      atomic.Int64
	maintaining atomic.Bool
	// compactFailed stops retries for this launch after a failed compaction
	// (a full disk would otherwise recopy the file every 500 writes).
	compactFailed atomic.Bool
	// panicked: a panic was recovered during this launch (counted once).
	panicked atomic.Bool
	// sweepIndex: an evicted record did not open, so its index entry needs
	// the full sweep (set and cleared inside the eviction transaction).
	sweepIndex bool
	background sync.WaitGroup
	// opener opens cache.db (openNoFollow); tests make a reopen fail.
	opener func(string, int, os.FileMode) (*os.File, error)
	// lost tells the owner once a failed reopen made the store unusable.
	lost lostSignal
}

// Open opens (or creates) the cache in dir with the 32-byte master key.
// ErrCorrupt means the file or key cannot be trusted; the app preserves the
// file in memory mode because a restored legacy cache can look corrupt.
// ErrCacheUnavailable also leaves the file untouched (ADR §11.6, F10).
// The caller runs Maintain in the background after the first paint.
func Open(dir string, masterKey []byte) (Store, error) {
	seal, err := newSealer(masterKey)
	if err != nil {
		return nil, invalid("cache key")
	}
	path := filepath.Join(dir, config.CacheFileName)
	if err := prepare(dir, path); err != nil {
		seal.destroy()
		return nil, err
	}
	db, err := openBolt(path, openNoFollow)
	if err != nil {
		seal.destroy()
		return nil, err
	}
	if err := initMeta(db, seal); err != nil {
		if errors.Is(err, errPanicked) { // likely damage: check now, wipe only on proof
			err = errClass("open", ErrCacheUnavailable)
			if checkIntegrity(db) {
				err = errClass("open", ErrCorrupt)
			}
		}
		_ = db.Close()
		seal.destroy()
		return nil, err
	}
	if err := runPendingCheck(db, seal); err != nil {
		_ = db.Close()
		seal.destroy()
		return nil, err
	}
	return &boltStore{db: db, dir: dir, path: path, seal: seal, limits: defaultCaps(), opener: openNoFollow}, nil
}

func prepare(dir, path string) error {
	if err := prepareDir(dir); err != nil {
		return err
	}
	if err := removeLeftovers(dir); err != nil {
		return err
	}
	return checkFile(path)
}

func openBolt(path string, opener func(string, int, os.FileMode) (*os.File, error)) (*bolt.DB, error) {
	db, err := bolt.Open(path, fileMode, &bolt.Options{Timeout: config.CacheOpenTimeout, OpenFile: opener})
	if err != nil {
		return nil, classifyOpen(err)
	}
	return db, nil
}

// classifyOpen: only a format, checksum or version error is corruption.
// A lock timeout, permissions, ENOSPC or I/O never wipes (security F10).
func classifyOpen(err error) error {
	switch {
	case errors.Is(err, berrors.ErrInvalid), errors.Is(err, berrors.ErrChecksum), errors.Is(err, berrors.ErrVersionMismatch):
		return errClass("open", ErrCorrupt)
	default:
		return errClass("open", ErrCacheUnavailable)
	}
}

// read runs fn in a read transaction while the store is open.
func (s *boltStore) read(op string, fn func(tx *bolt.Tx) error) (err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defer recoverPanic(op, &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	return txError(op, s.db.View(fn))
}

// write runs fn in a write transaction and counts the write for eviction.
func (s *boltStore) write(op string, fn func(tx *bolt.Tx) error) (err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	defer recoverPanic(op, &err, s.markCheckPending)
	if s.db == nil {
		return ErrClosed
	}
	if err := txError(op, s.db.Update(fn)); err != nil {
		return err
	}
	if s.writes.Add(1)%config.CacheEvictEveryWrites == 0 && s.maintaining.CompareAndSwap(false, true) {
		s.background.Add(1) // under the read lock, so Close/Wipe see it
		go func() {
			defer s.background.Done()
			defer s.maintaining.Store(false)
			_ = s.Maintain()
		}()
	}
	return nil
}

// txError keeps our own classed errors and turns anything else (a bbolt or
// I/O error) into ErrCacheUnavailable, without its text.
func txError(op string, err error) error {
	if err == nil {
		return nil
	}
	var ce *classError
	if errors.As(err, &ce) || errors.Is(err, ErrClosed) {
		return err
	}
	return errClass(op, ErrCacheUnavailable)
}

func (s *boltStore) Close() error {
	s.mu.Lock()
	err := s.closeLocked()
	s.mu.Unlock()
	s.background.Wait()
	return err
}

func (s *boltStore) Wipe() error {
	s.mu.Lock()
	closeErr := s.closeLocked()
	s.mu.Unlock()
	s.background.Wait()
	if err := WipeDir(s.dir); err != nil {
		return err
	}
	if closeErr != nil && !errors.Is(closeErr, ErrClosed) {
		return closeErr
	}
	return nil
}

func (s *boltStore) closeLocked() error {
	if s.db == nil {
		s.seal.destroy() // a lost store may still hold the key (idempotent)
		return ErrClosed
	}
	s.clearPanicCount() // a launch with no panic ends the streak
	err := s.db.Close()
	s.db = nil
	s.seal.destroy()
	if err != nil {
		return errClass("close", ErrCacheUnavailable)
	}
	return nil
}
