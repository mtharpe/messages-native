package cache

import (
	"bytes"
	"crypto/hmac"
	"errors"
	"strconv"

	bolt "go.etcd.io/bbolt"
)

// Keys of the meta bucket; every value is sealed like any other record.
var (
	metaSchema   = []byte("schema")
	metaKeyCheck = []byte("keycheck")
	metaPhone    = []byte("phone")
	metaCompact  = []byte("compact")
	metaCheck    = []byte("check")
)

const (
	schemaVersion = "1"
	keyCheckValue = "dev.messagesnative.app/cache/v1/keycheck"
	flagSet       = "1"
	flagClear     = "0"
	phoneHashLen  = 16
)

// initMeta creates the buckets and writes schema + key-check on a new file,
// or verifies them on an existing one. A key-check failure is ErrCorrupt.
func initMeta(db *bolt.DB, seal *sealer) (err error) {
	defer func() {
		if recover() != nil {
			err = errPanicked
		}
	}()
	err = db.Update(func(tx *bolt.Tx) error {
		meta, err := tx.CreateBucketIfNotExists(bucketMeta)
		if err != nil {
			return err
		}
		if meta.Get(metaKeyCheck) == nil {
			if hasData(tx) {
				return errClass("open", ErrCorrupt) // data without a key-check
			}
			return writeNewMeta(tx, meta, seal)
		}
		if err := verifyMeta(meta, seal); err != nil {
			return err
		}
		return createDataBuckets(tx) // a file from before a bucket existed (avatars, #21)
	})
	if err != nil {
		return txError("open", err)
	}
	return nil
}

func hasData(tx *bolt.Tx) bool {
	for _, name := range dataBuckets {
		if b := tx.Bucket(name); b != nil {
			if k, _ := b.Cursor().First(); k != nil {
				return true
			}
		}
	}
	return false
}

func createDataBuckets(tx *bolt.Tx) error {
	for _, name := range dataBuckets {
		if _, err := tx.CreateBucketIfNotExists(name); err != nil {
			return err
		}
	}
	return nil
}

func writeNewMeta(tx *bolt.Tx, meta *bolt.Bucket, seal *sealer) error {
	if err := createDataBuckets(tx); err != nil {
		return err
	}
	if err := putSealed(seal, meta, bucketMeta, metaSchema, []byte(schemaVersion)); err != nil {
		return err
	}
	return putSealed(seal, meta, bucketMeta, metaKeyCheck, []byte(keyCheckValue))
}

func verifyMeta(meta *bolt.Bucket, seal *sealer) error {
	check, err := getSealed(seal, meta, bucketMeta, metaKeyCheck)
	if err != nil || !bytes.Equal(check, []byte(keyCheckValue)) {
		return errClass("open", ErrCorrupt) // wrong key or tampered file
	}
	schema, err := getSealed(seal, meta, bucketMeta, metaSchema)
	if err != nil || string(schema) != schemaVersion {
		return errClass("open", ErrCorrupt)
	}
	return nil
}

// putSealed seals value under (bucketID, key) and stores it in b.
func putSealed(seal *sealer, b *bolt.Bucket, bucketID, key, value []byte) error {
	sealed, err := seal.seal(bucketID, key, value)
	if err != nil {
		return err
	}
	return b.Put(key, sealed)
}

// errMissing: no record under that key.
var errMissing = errors.New("record missing")

// getSealed returns the opened value, errMissing, or errOpen.
func getSealed(seal *sealer, b *bolt.Bucket, bucketID, key []byte) ([]byte, error) {
	v := b.Get(key)
	if v == nil {
		return nil, errMissing
	}
	return seal.open(bucketID, key, v)
}

// markCompactPending records that deleted ciphertext may sit in free pages,
// so the next Maintain compacts even after a quit or crash (R-CA-8).
// Overwrites (a status update, a moved timestamp, a tmp-ID replacement) also
// leave the previous ciphertext of the SAME message in free pages and do not
// set the flag: that is accepted, since the message itself is still cached.
// So "flag clear" does not mean "no stale ciphertext", only "nothing deleted".
func markCompactPending(tx *bolt.Tx, seal *sealer) error {
	return putSealed(seal, tx.Bucket(bucketMeta), bucketMeta, metaCompact, []byte(flagSet))
}

func compactPending(tx *bolt.Tx, seal *sealer) bool {
	v, err := getSealed(seal, tx.Bucket(bucketMeta), bucketMeta, metaCompact)
	// An unreadable flag counts as set: compacting is always safe.
	return (err == nil && string(v) == flagSet) || errors.Is(err, errOpen)
}

func clearCompactPending(tx *bolt.Tx, seal *sealer) error {
	return putSealed(seal, tx.Bucket(bucketMeta), bucketMeta, metaCompact, []byte(flagClear))
}

// panicLaunchesBeforeWipe: after this many consecutive launches that hit a
// recovered panic, the next Open treats the file as corrupt even if bbolt's
// check passes, so a deterministic panic that tx.Check cannot see does not
// keep the cache in memory mode forever (security, R-CA-6).
const panicLaunchesBeforeWipe = 3

// markCheckPending records, after a recovered panic, that the next Open must
// run an integrity check, and counts this launch once. Best effort: if the
// file is too broken to write, the next Open's bbolt format and checksum
// checks still catch it.
func (s *boltStore) markCheckPending() {
	defer func() { _ = recover() }()
	if s.db == nil || !s.panicked.CompareAndSwap(false, true) {
		return // closed, or this launch is already counted
	}
	_ = s.db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		return putSealed(s.seal, meta, bucketMeta, metaCheck, []byte(strconv.Itoa(panicLaunches(meta, s.seal)+1)))
	})
}

// panicLaunches reads the consecutive-panic count (0 when absent or unreadable).
func panicLaunches(meta *bolt.Bucket, seal *sealer) int {
	v, err := getSealed(seal, meta, bucketMeta, metaCheck)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(string(v))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// clearPanicCount resets the count after a launch with no panic. Called on a
// clean Close; best effort.
func (s *boltStore) clearPanicCount() {
	defer func() { _ = recover() }()
	if s.db == nil || s.panicked.Load() {
		return
	}
	_ = s.db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		if panicLaunches(meta, s.seal) == 0 {
			return nil
		}
		return putSealed(s.seal, meta, bucketMeta, metaCheck, []byte(strconv.Itoa(0)))
	})
}

// runPendingCheck runs bbolt's integrity check when panics were recorded.
// ErrCorrupt (caller preserves the file) if the check reports errors, or after
// panicLaunchesBeforeWipe launches in a row that panicked; otherwise the
// cache opens normally and the count stays until a clean launch resets it.
func runPendingCheck(db *bolt.DB, seal *sealer) (err error) {
	defer func() {
		if recover() != nil {
			err = errClass("open", ErrCacheUnavailable)
		}
	}()
	launches := 0
	if err := db.View(func(tx *bolt.Tx) error {
		launches = panicLaunches(tx.Bucket(bucketMeta), seal)
		return nil
	}); err != nil {
		return errClass("open", ErrCacheUnavailable)
	}
	if launches == 0 {
		return nil
	}
	if launches >= panicLaunchesBeforeWipe || checkIntegrity(db) {
		return errClass("open", ErrCorrupt)
	}
	return nil
}

// checkIntegrity reports whether bbolt's consistency check found errors. A
// check that cannot run or panics proves nothing, so it reports false.
func checkIntegrity(db *bolt.DB) (corrupt bool) {
	defer func() {
		if recover() != nil {
			corrupt = false
		}
	}()
	_ = db.View(func(tx *bolt.Tx) error {
		for err := range tx.Check() { // drain the channel fully
			if err != nil {
				corrupt = true
			}
		}
		return nil
	})
	return corrupt
}

func (s *boltStore) BindPhone(phoneDeviceID string) error {
	if err := checkID("phone device ID", phoneDeviceID); err != nil {
		return err
	}
	return s.write("bind phone", func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		want := s.seal.index(phoneHashLen, "phone", phoneDeviceID)
		got, err := getSealed(s.seal, meta, bucketMeta, metaPhone)
		switch {
		case errors.Is(err, errMissing):
			return putSealed(s.seal, meta, bucketMeta, metaPhone, want)
		case err != nil || !hmac.Equal(got, want):
			return errClass("bind phone", ErrPhoneChanged)
		}
		return nil
	})
}
