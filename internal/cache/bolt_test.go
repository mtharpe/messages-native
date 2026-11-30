package cache

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

func cacheFile(dir string) string { return filepath.Join(dir, config.CacheFileName) }

func TestOpenCreatesPrivateDirAndFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", config.CacheDirName)
	openTestStore(t, dir, testKey(t))
	assertMode(t, dir, dirMode)
	assertMode(t, cacheFile(dir), fileMode)
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode %o, want %o", filepath.Base(path), got, want)
	}
}

func TestOpenTightensWideModes(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.Close())
	must(t, os.Chmod(dir, 0o755))
	must(t, os.Chmod(cacheFile(dir), 0o644))
	openTestStore(t, dir, key)
	assertMode(t, dir, dirMode)
	assertMode(t, cacheFile(dir), fileMode)
}

func TestOpenRefusesSymlinks(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		real := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		must(t, os.Symlink(real, link))
		if _, err := Open(link, testKey(t)); !errors.Is(err, ErrCacheUnavailable) {
			t.Fatalf("got %v, want ErrCacheUnavailable", err)
		}
		assertEmpty(t, real)
	})
	t.Run("file", func(t *testing.T) {
		dir, target := t.TempDir(), filepath.Join(t.TempDir(), "elsewhere.db")
		must(t, os.WriteFile(target, nil, 0o600))
		must(t, os.Symlink(target, cacheFile(dir)))
		if _, err := Open(dir, testKey(t)); !errors.Is(err, ErrCacheUnavailable) {
			t.Fatalf("got %v, want ErrCacheUnavailable", err)
		}
		if info, _ := os.Stat(target); info.Size() != 0 {
			t.Fatal("bbolt wrote through the symlink")
		}
	})
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("%s is not empty: %v", dir, entries)
	}
}

func TestDataSurvivesRestart(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertConversations([]domain.Conversation{conv("a", 1)}))
	must(t, s.UpsertMessages("a", msgs("a", 3)))
	must(t, s.EnqueueOutbox(outboxItem(1)))
	must(t, s.Close())

	s = openTestStore(t, dir, key)
	convs, err := s.Conversations(10)
	must(t, err)
	page, err := s.Messages("a", nil, 10)
	must(t, err)
	queued, err := s.Outbox()
	must(t, err)
	if len(convs) != 1 || len(page) != 3 || len(queued) != 1 || queued[0].ID != "o1" {
		t.Fatalf("after restart: %d convs, %d messages, %d queued", len(convs), len(page), len(queued))
	}
}

func TestOpenWithWrongKeyIsCorrupt(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey(t))
	must(t, err)
	must(t, s.Close())
	if _, err := Open(dir, testKey(t)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v, want ErrCorrupt", err)
	}
}

func TestOpenCorruptFiles(t *testing.T) {
	cases := map[string][]byte{
		"garbage":   bytes.Repeat([]byte("CANARY-NOT-A-DB "), 4096),
		"truncated": []byte("short"),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			must(t, os.WriteFile(cacheFile(dir), content, 0o600))
			_, err := Open(dir, testKey(t))
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("got %v, want ErrCorrupt", err)
			}
			if bytes.Contains([]byte(err.Error()), []byte("CANARY")) {
				t.Fatalf("error quotes file content: %v", err)
			}
		})
	}
}

// F10: a second instance holding the lock is unavailable, never corrupt.
func TestSecondOpenIsUnavailableAndLeavesFile(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s := openTestStore(t, dir, key)
	must(t, s.UpsertMessages("c", msgs("c", 2)))
	start := time.Now()
	_, err := Open(dir, key)
	if !errors.Is(err, ErrCacheUnavailable) || errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v, want ErrCacheUnavailable", err)
	}
	if waited := time.Since(start); waited > 3*config.CacheOpenTimeout {
		t.Fatalf("lock wait %v exceeds the timeout", waited)
	}
	page, err := s.Messages("c", nil, 10)
	if err != nil || len(page) != 2 {
		t.Fatalf("first instance lost data: %v, %d", err, len(page))
	}
}

func TestOpenUnreadableDirIsUnavailable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	parent := t.TempDir()
	must(t, os.Chmod(parent, 0o500))
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	if _, err := Open(filepath.Join(parent, "cache"), testKey(t)); !errors.Is(err, ErrCacheUnavailable) {
		t.Fatalf("got %v, want ErrCacheUnavailable", err)
	}
}

func TestStartupRemovesCompactionLeftovers(t *testing.T) {
	dir := t.TempDir()
	leftover := filepath.Join(dir, compactPrefix+"deadbeef")
	must(t, os.WriteFile(leftover, []byte("CANARY-BODY-old"), 0o600))
	openTestStore(t, dir, testKey(t))
	if _, err := os.Lstat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("compaction leftover survived startup")
	}
}

func TestWipeRemovesWholeDirectory(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey(t))
	must(t, err)
	must(t, s.UpsertMessages("c", msgs("c", 2)))
	must(t, os.WriteFile(filepath.Join(dir, compactPrefix+"0001"), []byte("x"), 0o600))
	must(t, s.Wipe())
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cache directory survived Wipe")
	}
	if err := s.UpsertMessages("c", msgs("c", 1)); !errors.Is(err, ErrClosed) {
		t.Fatalf("after wipe: got %v, want ErrClosed", err)
	}
	exists, err := Exists(dir)
	if err != nil || exists {
		t.Fatalf("Exists after wipe = %v, %v", exists, err)
	}
	must(t, WipeDir(dir)) // already gone: no error
}

// R-CA-2: a sealed value moved to another key or bucket fails to open; the
// bad record alone is dropped and the store keeps working (R-CA-6).
func TestMovedRecordsFailAuthentication(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertConversations([]domain.Conversation{conv("a", 1), conv("b", 2)}))
	must(t, s.EnqueueOutbox(outboxItem(1)))
	must(t, s.Close())

	db, err := bolt.Open(cacheFile(dir), fileMode, nil)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		convs := tx.Bucket(bucketConvs)
		k, v := convs.Cursor().First()
		moved := cloneBytes(v)
		if err := convs.Put(append(cloneBytes(k[:len(k)-1]), k[len(k)-1]^1), moved); err != nil { // other key
			return err
		}
		return tx.Bucket(bucketOutbox).Put([]byte("swapped-in"), moved) // other bucket
	}))
	must(t, db.Close())

	s = openTestStore(t, dir, key) // key-check still passes
	got, err := s.Conversations(10)
	must(t, err)
	if len(got) != 2 {
		t.Fatalf("got %d conversations, want the 2 genuine ones", len(got))
	}
	queued, err := s.Outbox()
	must(t, err)
	if len(queued) != 1 || queued[0].ID != "o1" {
		t.Fatalf("outbox %+v, want only o1", queued)
	}
	pending := false
	must(t, s.(*boltStore).db.View(func(tx *bolt.Tx) error {
		pending = compactPending(tx, s.(*boltStore).seal)
		if n := tx.Bucket(bucketConvs).Stats().KeyN; n != 2 {
			t.Errorf("bad conversation record not dropped: %d keys", n)
		}
		return nil
	}))
	if !pending {
		t.Fatal("dropping a bad record did not mark a compaction")
	}
}

const (
	canaryBody  = "CANARY-BODY-7f3a"
	canaryPhone = "+15550100777"
	canaryID    = "CANARY-ID-91c2"
)

// R-CA-3: no ID, phone number, name or text in clear, in any file of the
// cache directory, before and after a compaction.
func TestCanaryScanOfCacheDirectory(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir, testKey(t))
	c := domain.Conversation{
		ID: canaryID, Name: "CANARY-NAME " + canaryPhone, LastActivity: base, Preview: canaryBody,
		Participants: []domain.Participant{{ID: canaryPhone, Name: "CANARY-NAME"}},
	}
	must(t, s.UpsertConversations([]domain.Conversation{c}))
	m := domain.Message{ID: canaryID + "-m", ConvID: canaryID, SenderID: canaryPhone, SenderName: "CANARY-NAME", Text: canaryBody, Timestamp: base}
	must(t, s.UpsertMessages(canaryID, []domain.Message{m}))
	tmp := domain.NewTmpID()
	must(t, s.EnqueueOutbox(domain.OutboxItem{ID: canaryID + "-o", ConvID: canaryID, Text: canaryBody, TmpID: tmp, PairingHash: "h"}))
	must(t, s.BindPhone(canaryPhone))
	must(t, s.SetPinOverride(canaryID, PinLocal, base))
	must(t, s.PutAvatar(canaryPhone, []byte("\xff\xd8\xff"+canaryBody), base))
	scanDir(t, dir, canaryBody, canaryPhone, canaryID, "CANARY-NAME", tmp)

	must(t, s.DeleteMessage(canaryID, m.ID))
	must(t, s.Maintain())
	scanDir(t, dir, canaryBody, canaryPhone, canaryID, "CANARY-NAME", tmp)
}

func scanDir(t *testing.T, dir string, canaries ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	must(t, err)
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		must(t, err)
		for _, c := range canaries {
			if bytes.Contains(raw, []byte(c)) {
				t.Fatalf("%s contains %q in clear", e.Name(), c)
			}
		}
	}
}

// R-CA-8 / F8: after a delete, the old ciphertext must not stay in free
// pages once Maintain ran, and the pending flag survives a restart.
func TestDeletionIsCompactedAway(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	victim := msg("c", 1)
	var sealed []byte
	bs := s.(*boltStore)
	must(t, bs.db.View(func(tx *bolt.Tx) error {
		mb := tx.Bucket(bucketMessages).Bucket(bs.convKey("c"))
		sealed = cloneBytes(mb.Get(bs.recordKey("c", victim.ID, victim.Timestamp)))
		return nil
	}))
	if len(sealed) == 0 {
		t.Fatal("victim record not found")
	}
	must(t, s.DeleteMessage("c", victim.ID))
	must(t, s.Close()) // quit before any compaction

	s = openTestStore(t, dir, key)
	bs = s.(*boltStore)
	need, err := bs.needsCompaction()
	must(t, err)
	if !need {
		t.Fatal("pending compaction lost across a restart")
	}
	must(t, s.Maintain())
	raw, err := os.ReadFile(cacheFile(dir))
	must(t, err)
	if bytes.Contains(raw, sealed) {
		t.Fatal("deleted ciphertext still in the file after compaction")
	}
	need, err = bs.needsCompaction()
	must(t, err)
	if need {
		t.Fatal("pending flag not cleared by compaction")
	}
	page, err := s.Messages("c", nil, 10)
	must(t, err)
	if len(page) != 2 {
		t.Fatalf("compaction lost data: %d messages", len(page))
	}
	assertMode(t, cacheFile(dir), fileMode)
	scanDir(t, dir) // and no temp file left: only cache.db
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("files after compaction: %v", entries)
	}
}

func TestBackgroundEvictionEveryNWrites(t *testing.T) {
	s := boltFactory(t, caps{conversations: 10, perConversation: 5, bytes: 1 << 30})
	for i := range config.CacheEvictEveryWrites {
		must(t, s.UpsertMessages("c", []domain.Message{msg("c", i)}))
	}
	bs := s.(*boltStore)
	bs.background.Wait()
	page, err := s.Messages("c", nil, 1000)
	must(t, err)
	if len(page) != 5 {
		t.Fatalf("after %d writes: %d messages, want the cap of 5", config.CacheEvictEveryWrites, len(page))
	}
}

func TestOpenRejectsBadKeyLength(t *testing.T) {
	if _, err := Open(t.TempDir(), make([]byte, 16)); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("got %v, want ErrInvalidArgument", err)
	}
}

// A key that is not a record key (tampering, damage) must not panic the
// background eviction: it is dropped and the rest is kept.
func TestMalformedMessageKeyIsDropped(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	ck := s.(*boltStore).convKey("c")
	must(t, s.Close())

	db, err := bolt.Open(cacheFile(dir), fileMode, nil)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketMessages).Bucket(ck).Put([]byte{1, 2, 3}, []byte("junk"))
	}))
	must(t, db.Close())

	s = openTestStore(t, dir, key)
	must(t, s.Maintain())
	page, err := s.Messages("c", nil, 10)
	must(t, err)
	if len(page) != 3 {
		t.Fatalf("got %d messages, want the 3 genuine ones", len(page))
	}
	must(t, s.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if tx.Bucket(bucketMessages).Bucket(ck).Get([]byte{1, 2, 3}) != nil {
			t.Error("malformed key not dropped")
		}
		return nil
	}))
}

// A panic inside a transaction (a bug of ours, or bbolt on a damaged page)
// is memory mode, never a wipe: the panic text is dropped, no lock is left
// held, and the next Open runs an integrity check. On a healthy file the
// check passes, the flag is cleared and every message, outbox item included,
// is still there.
func TestPanicIsUnavailableThenCheckedAtNextOpen(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertMessages("c", msgs("c", 2)))
	must(t, s.EnqueueOutbox(outboxItem(1)))
	bs := s.(*boltStore)
	err = bs.read("probe", func(*bolt.Tx) error { panic("CANARY-PANIC " + canaryBody) })
	if !errors.Is(err, ErrCacheUnavailable) || errors.Is(err, ErrCorrupt) || bytes.Contains([]byte(err.Error()), []byte("CANARY")) {
		t.Fatalf("read panic: got %v, want ErrCacheUnavailable without the panic text", err)
	}
	err = bs.write("probe", func(*bolt.Tx) error { panic("boom") })
	if !errors.Is(err, ErrCacheUnavailable) {
		t.Fatalf("write panic: got %v, want ErrCacheUnavailable", err)
	}
	must(t, s.UpsertMessages("c", msgs("c", 3))) // locks released, store usable
	flag := func(s Store) (set bool) {
		bs := s.(*boltStore)
		must(t, bs.db.View(func(tx *bolt.Tx) error {
			v, err := getSealed(bs.seal, tx.Bucket(bucketMeta), bucketMeta, metaCheck)
			set = err == nil && string(v) != "0"
			return nil
		}))
		return set
	}
	if !flag(s) {
		t.Fatal("check-pending flag not recorded after a panic")
	}
	must(t, s.Close())

	s = openTestStore(t, dir, key) // healthy file: the check passes
	page, err := s.Messages("c", nil, 10)
	must(t, err)
	queued, err := s.Outbox()
	must(t, err)
	if len(page) != 3 || len(queued) != 1 {
		t.Fatalf("data lost after a panic: %d messages, %d queued", len(page), len(queued))
	}
}

func TestCheckIntegrityOnHealthyFile(t *testing.T) {
	s := boltFactory(t, defaultCaps())
	must(t, s.UpsertMessages("c", msgs("c", 50)))
	if checkIntegrity(s.(*boltStore).db) {
		t.Fatal("a healthy file failed the integrity check")
	}
}

// After a failed compaction, the store stops retrying for this launch and
// leaves the flag set for the next one.
func TestFailedCompactionBacksOff(t *testing.T) {
	s := boltFactory(t, defaultCaps())
	bs := s.(*boltStore)
	must(t, s.UpsertMessages("c", msgs("c", 2)))
	must(t, s.DeleteMessage("c", msg("c", 0).ID))
	bs.compactFailed.Store(true) // as if compact() had failed once
	need, err := bs.needsCompaction()
	must(t, err)
	if need {
		t.Fatal("compaction retried in the same launch after a failure")
	}
	must(t, bs.db.View(func(tx *bolt.Tx) error {
		if !compactPending(tx, bs.seal) {
			t.Error("pending flag cleared without a compaction")
		}
		return nil
	}))
}

// A panic on three launches in a row means the file is treated as corrupt,
// even if bbolt's check passes; a clean launch in between resets the streak.
func TestRepeatedPanicLaunchesWipe(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	panicLaunch := func() error {
		s, err := Open(dir, key)
		if err != nil {
			return err
		}
		_ = s.(*boltStore).read("probe", func(*bolt.Tx) error { panic("boom") })
		_ = s.(*boltStore).read("probe", func(*bolt.Tx) error { panic("again") }) // counted once
		return s.Close()
	}
	must(t, panicLaunch())
	must(t, panicLaunch())
	s, err := Open(dir, key) // a clean launch resets the streak
	must(t, err)
	must(t, s.Close())
	must(t, panicLaunch())
	must(t, panicLaunch())
	must(t, panicLaunch())
	if _, err := Open(dir, key); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("after 3 panicking launches: got %v, want ErrCorrupt", err)
	}
}

// A damaged pin override is dropped on read, the others kept (code review L3).
func TestDamagedPinOverrideIsDropped(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.SetPinOverride("a", PinLocal, base))
	must(t, s.SetPinOverride("b", PinLocal, base))
	bs := s.(*boltStore)
	victim := bs.pinKey("a")
	must(t, s.Close())
	db, err := bolt.Open(cacheFile(dir), fileMode, nil)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketMeta).Put(victim, []byte("not a sealed value at all"))
	}))
	must(t, db.Close())
	s = openTestStore(t, dir, key)
	pins, err := s.PinOverrides()
	if err != nil || len(pins) != 1 || pins[0].ConvID != "b" {
		t.Fatalf("pins %+v %v, want only b", pins, err)
	}
	must(t, s.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if tx.Bucket(bucketMeta).Get(victim) != nil {
			t.Error("damaged override left in place")
		}
		return nil
	}))
}

// Code review L2 (#16): an evicted record that does not open leaves no index
// entry behind (the sweep runs only in that case).
func TestEvictionSweepsIndexOfUndecryptableRecord(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s, err := Open(dir, key)
	must(t, err)
	must(t, s.UpsertConversations([]domain.Conversation{conv("c", 1)}))
	must(t, s.UpsertMessages("c", msgs("c", 4)))
	bs := s.(*boltStore)
	oldest := msg("c", 0)
	rk := bs.recordKey("c", oldest.ID, oldest.Timestamp)
	ik := bs.msgIndexKey("c", oldest.ID)
	ck := bs.convKey("c")
	must(t, s.Close())
	db, err := bolt.Open(cacheFile(dir), fileMode, nil)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error { // damage the oldest record's value
		return tx.Bucket(bucketMessages).Bucket(ck).Put(rk, []byte("garbage, not sealed"))
	}))
	must(t, db.Close())

	s = openTestStore(t, dir, key)
	s.(*boltStore).limits = caps{conversations: 10, perConversation: 2, bytes: 1 << 30}
	must(t, s.Maintain()) // evicts the 2 oldest, one of them undecryptable
	must(t, s.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if tx.Bucket(bucketMsgIndex).Get(ik) != nil {
			t.Error("index entry of the undecryptable evicted record left behind")
		}
		return nil
	}))
	page, err := s.Messages("c", nil, 10)
	if err != nil || len(page) != 2 {
		t.Fatalf("kept %d messages (%v), want 2", len(page), err)
	}
}
