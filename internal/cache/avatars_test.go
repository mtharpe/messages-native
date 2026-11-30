package cache

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

func photo(fill byte, n int) []byte { return bytes.Repeat([]byte{fill}, n) }

func conversationWith(id string, participantIDs ...string) domain.Conversation {
	c := domain.Conversation{ID: id, LastActivity: base}
	for _, p := range participantIDs {
		c.Participants = append(c.Participants, domain.Participant{ID: p})
	}
	return c
}

func rawAvatars(t *testing.T, s Store) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	must(t, s.(*boltStore).db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketAvatars).ForEach(func(k, v []byte) error {
			out[string(k)] = cloneBytes(v)
			return nil
		})
	}))
	return out
}

func TestAvatarRoundTrip(t *testing.T) {
	s := openTestStore(t, t.TempDir(), testKey(t))
	if _, ok, err := s.Avatar("p1"); err != nil || ok {
		t.Fatalf("Avatar before any put = %v, %v; want absent", ok, err)
	}
	at := base.Add(time.Hour)
	must(t, s.PutAvatar("p1", photo(1, 900), at))
	must(t, s.PutAvatar("p2", nil, at)) // "no photo"
	a, ok, err := s.Avatar("p1")
	must(t, err)
	if !ok || a.ParticipantID != "p1" || !bytes.Equal(a.JPEG, photo(1, 900)) || !a.FetchedAt.Equal(at) {
		t.Fatalf("Avatar(p1) = %+v, %v", a, ok)
	}
	a, ok, err = s.Avatar("p2")
	must(t, err)
	if !ok || len(a.JPEG) != 0 {
		t.Fatalf("Avatar(p2) = %+v, %v; want a cached no-photo", a, ok)
	}
	must(t, s.PutAvatar("p1", nil, at.Add(time.Hour))) // photo removed on the phone
	if a, _, _ := s.Avatar("p1"); len(a.JPEG) != 0 {
		t.Fatal("an empty answer did not replace the photo")
	}
	if _, _, err := s.Avatar(""); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("Avatar(\"\") = %v, want ErrInvalidArgument", err)
	}
	if err := s.PutAvatar("", nil, time.Time{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("PutAvatar(no ID) = %v, want ErrInvalidArgument", err)
	}
}

// R-CA-10: every avatar record has one sealed size, whatever it holds, and
// its key is the length-prefixed HMAC, never the ID.
func TestAvatarRecordsAreOneSizeUnderHMACKeys(t *testing.T) {
	s := openTestStore(t, t.TempDir(), testKey(t))
	puts := []Avatar{
		{ParticipantID: "a", FetchedAt: base},
		{ParticipantID: "b", JPEG: photo(2, 100), FetchedAt: base},
		{ParticipantID: strings.Repeat("c", 40), JPEG: photo(3, config.AvatarMaxStoredBytes), FetchedAt: base},
	}
	for _, a := range puts {
		must(t, s.PutAvatar(a.ParticipantID, a.JPEG, a.FetchedAt))
	}
	raw := rawAvatars(t, s)
	size := -1
	for _, v := range raw {
		if size >= 0 && len(v) != size {
			t.Fatalf("sealed avatar records differ in size: %d and %d", size, len(v))
		}
		size = len(v)
	}
	bs := s.(*boltStore)
	for _, a := range puts {
		key := bs.avatarKey(a.ParticipantID)
		if len(key) != avatarHashLen || !bytes.Equal(key, bs.seal.index(avatarHashLen, "avatar", a.ParticipantID)) {
			t.Fatal("avatar key is not HMAC(kIdx, \"avatar\", id)[:16]")
		}
		if bytes.Equal(key, bs.seal.index(avatarHashLen, "avatar"+a.ParticipantID)) {
			t.Fatal("avatar key equals the concatenated label ‖ ID")
		}
		if _, ok := raw[string(key)]; !ok {
			t.Fatalf("no record under the key of %q", a.ParticipantID)
		}
	}
}

// R-CA-10 MUST: a photo that does not fit the record is "no photo", never cut.
func TestAvatarThatDoesNotFitIsNoPhoto(t *testing.T) {
	s := openTestStore(t, t.TempDir(), testKey(t))
	longID := strings.Repeat("x", config.AvatarRecordOverheadBytes) // header + ID + max photo > record
	must(t, s.PutAvatar(longID, photo(4, config.AvatarMaxStoredBytes), base))
	must(t, s.PutAvatar("big", photo(5, config.AvatarMaxStoredBytes+1), base))
	for _, id := range []string{longID, "big"} {
		a, ok, err := s.Avatar(id)
		must(t, err)
		if !ok || len(a.JPEG) != 0 {
			t.Fatalf("Avatar(%.8s…) = %d bytes, %v; want a cached no-photo", id, len(a.JPEG), ok)
		}
	}
	if _, stored, err := encodeAvatar(Avatar{ParticipantID: "fits", JPEG: photo(6, config.AvatarMaxStoredBytes)}); err != nil || !stored {
		t.Fatalf("a maximal photo with a short ID did not fit: %v, %v", stored, err)
	}
	if err := s.PutAvatar(strings.Repeat("y", config.AvatarRecordSize), nil, time.Time{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("an ID longer than any record = %v, want ErrInvalidArgument", err)
	}
}

func TestDamagedAvatarIsDroppedAndAbsent(t *testing.T) {
	s := openTestStore(t, t.TempDir(), testKey(t))
	must(t, s.PutAvatar("p", photo(7, 50), base))
	bs := s.(*boltStore)
	key := bs.avatarKey("p")
	must(t, bs.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketAvatars)
		v := cloneBytes(b.Get(key))
		v[len(v)/2] ^= 0xFF
		return b.Put(key, v)
	}))
	if _, ok, err := s.Avatar("p"); err != nil || ok {
		t.Fatalf("damaged Avatar = %v, %v; want absent", ok, err)
	}
	if len(rawAvatars(t, s)) != 0 {
		t.Fatal("the damaged record was not dropped")
	}
}

// §13.4 eviction order: photos of participants in no cached conversation go
// first (and their bytes are compacted away, F8), then the oldest beyond the cap.
func TestAvatarEvictionDropsOrphansThenOldest(t *testing.T) {
	dir := t.TempDir()
	s := openTestStore(t, dir, testKey(t))
	must(t, s.UpsertConversations([]domain.Conversation{conversationWith("c1", "kept")}))
	must(t, s.PutAvatar("kept", photo(8, 64), base))
	must(t, s.PutAvatar("ORPHAN-CANARY", []byte("ORPHAN-PHOTO-CANARY"), base))
	must(t, s.Maintain())
	if _, ok, _ := s.Avatar("ORPHAN-CANARY"); ok {
		t.Fatal("orphan photo survived Maintain")
	}
	if _, ok, _ := s.Avatar("kept"); !ok {
		t.Fatal("a cached participant's photo was evicted")
	}
	scanDir(t, dir, "ORPHAN-PHOTO-CANARY")

	ids := make([]string, config.AvatarMaxCached+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("p%04d", i)
		must(t, s.PutAvatar(ids[i], nil, base.Add(time.Duration(i+1)*time.Minute)))
	}
	must(t, s.UpsertConversations([]domain.Conversation{conversationWith("group", ids...)}))
	must(t, s.Maintain())
	if _, ok, _ := s.Avatar(ids[0]); ok {
		t.Fatal("the oldest photo survived the cap")
	}
	for _, id := range []string{ids[1], ids[len(ids)-1]} {
		if _, ok, _ := s.Avatar(id); !ok {
			t.Fatalf("photo %s was evicted, want only the oldest", id)
		}
	}
	if n := len(rawAvatars(t, s)); n != config.AvatarMaxCached {
		t.Fatalf("%d avatar records after Maintain, want the cap %d", n, config.AvatarMaxCached)
	}
}

func TestWipeRemovesAvatars(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s := openTestStore(t, dir, key)
	must(t, s.PutAvatar("p", photo(9, 50), base))
	must(t, s.Wipe())
	s2 := openTestStore(t, dir, key)
	if _, ok, err := s2.Avatar("p"); err != nil || ok {
		t.Fatalf("Avatar after Wipe = %v, %v; want absent", ok, err)
	}
}

// A cache file written before #21 has no avatars bucket: Open adds it.
func TestOpenAddsAvatarsBucketToAnOlderFile(t *testing.T) {
	dir, key := t.TempDir(), testKey(t)
	s := openTestStore(t, dir, key)
	must(t, s.(*boltStore).db.Update(func(tx *bolt.Tx) error { return tx.DeleteBucket(bucketAvatars) }))
	must(t, s.Close())
	s2 := openTestStore(t, dir, key)
	must(t, s2.PutAvatar("p", nil, base))
	must(t, s2.Maintain())
}

// Memory mode keeps no photos: the Controller's LRU does (§13.4).
func TestMemoryStoreKeepsNoAvatars(t *testing.T) {
	s := NewMemory()
	must(t, s.PutAvatar("p", photo(1, 10), base))
	if _, ok, err := s.Avatar("p"); err != nil || ok {
		t.Fatalf("memory Avatar = %v, %v; want absent", ok, err)
	}
	if err := s.PutAvatar("", nil, time.Time{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("memory PutAvatar(no ID) = %v, want ErrInvalidArgument", err)
	}
	must(t, s.Close())
	if err := s.PutAvatar("p", nil, time.Time{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("PutAvatar after Close = %v, want ErrClosed", err)
	}
}

func TestDecodeAvatarRejectsInconsistentPlaintext(t *testing.T) {
	plain, _, err := encodeAvatar(Avatar{ParticipantID: "p", JPEG: photo(1, 10), FetchedAt: base})
	must(t, err)
	if _, ok := decodeAvatar(plain[:len(plain)-1]); ok {
		t.Fatal("short plaintext accepted")
	}
	bad := bytes.Clone(plain)
	bad[0], bad[1] = 0xFF, 0xFF // ID length beyond the record
	if _, ok := decodeAvatar(bad); ok {
		t.Fatal("ID length beyond the record accepted")
	}
	if _, ok := decodeAvatar(make([]byte, config.AvatarRecordSize)); ok {
		t.Fatal("empty ID accepted")
	}
}
