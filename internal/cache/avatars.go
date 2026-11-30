package cache

import (
	"cmp"
	"errors"
	"slices"
	"time"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/config"
)

// bucketAvatars holds the contact photos (docs/architecture.md §13.4). The key
// is HMAC(kIdx, "avatar", participantID)[:16], length-prefixed by the same
// helper as every other index key, so no ID appears in clear.
var bucketAvatars = []byte("avatars")

const avatarHashLen = 16

func (s *boltStore) avatarKey(participantID string) []byte {
	return s.seal.index(avatarHashLen, "avatar", participantID)
}

func (s *boltStore) Avatar(participantID string) (Avatar, bool, error) {
	if err := checkID("participant ID", participantID); err != nil {
		return Avatar{}, false, err
	}
	var out Avatar
	var found, damaged bool
	key := s.avatarKey(participantID)
	err := s.read("avatar", func(tx *bolt.Tx) error {
		out, found, damaged = Avatar{}, false, false
		plain, err := getSealed(s.seal, tx.Bucket(bucketAvatars), bucketAvatars, key)
		if errors.Is(err, errMissing) {
			return nil
		}
		if err != nil {
			damaged = true
			return nil
		}
		defer clear(plain)
		a, ok := decodeAvatar(plain)
		if !ok || a.ParticipantID != participantID {
			damaged = true
			return nil
		}
		out, found = a, true
		return nil
	})
	if err != nil {
		return Avatar{}, false, err
	}
	if damaged { // only that photo is lost: drop it and ask the phone again (R-CA-6)
		if err := s.dropBad(bucketAvatars, nil, [][]byte{key}); err != nil {
			return Avatar{}, false, err
		}
	}
	return out, found, nil
}

func (s *boltStore) PutAvatar(participantID string, jpeg []byte, fetchedAt time.Time) error {
	a := Avatar{ParticipantID: participantID, JPEG: jpeg, FetchedAt: fetchedAt}
	plain, _, err := encodeAvatar(a)
	if err != nil {
		return err
	}
	defer clear(plain)
	key := s.avatarKey(a.ParticipantID)
	return s.write("put avatar", func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketAvatars)
		replacing := b.Get(key) != nil
		if err := putSealed(s.seal, b, bucketAvatars, key, plain); err != nil {
			return err
		}
		if replacing { // the old photo's bytes stay in free pages until compaction (F8)
			return markCompactPending(tx, s.seal)
		}
		return nil
	})
}

// evictAvatars runs first in eviction (§13.4): it drops the photos of
// participants in no cached conversation, then the oldest beyond the cap.
// Orphans are found by key, without decrypting any photo; only an over-cap
// bucket (rare) is opened to read the fetch times. It reports whether
// anything was deleted.
func (s *boltStore) evictAvatars(tx *bolt.Tx) (bool, error) {
	b := tx.Bucket(bucketAvatars)
	wanted := s.cachedParticipantKeys(tx)
	var drop [][]byte
	kept := 0
	_ = b.ForEach(func(k, _ []byte) error {
		if wanted[string(k)] {
			kept++
		} else {
			drop = append(drop, cloneBytes(k))
		}
		return nil
	})
	if kept > config.AvatarMaxCached {
		drop = append(drop, s.oldestAvatars(tx, wanted, kept-config.AvatarMaxCached)...)
	}
	for _, k := range drop {
		if err := b.Delete(k); err != nil {
			return false, err
		}
	}
	return len(drop) > 0, nil
}

// cachedParticipantKeys is the avatar key of every participant of every
// cached conversation (ours included: harmless, never asked for).
func (s *boltStore) cachedParticipantKeys(tx *bolt.Tx) map[string]bool {
	wanted := map[string]bool{}
	_ = tx.Bucket(bucketConvs).ForEach(func(k, v []byte) error {
		if c, ok := s.openConversation(k, v); ok {
			for _, p := range c.Participants {
				if p.ID != "" {
					wanted[string(s.avatarKey(p.ID))] = true
				}
			}
		}
		return nil
	})
	return wanted
}

// oldestAvatars returns the keys of the n oldest wanted records by fetch
// time. A record that does not open counts as the oldest.
func (s *boltStore) oldestAvatars(tx *bolt.Tx, wanted map[string]bool, n int) [][]byte {
	type aged struct {
		key []byte
		at  int64
	}
	var all []aged
	_ = tx.Bucket(bucketAvatars).ForEach(func(k, v []byte) error {
		if !wanted[string(k)] {
			return nil
		}
		at := int64(0)
		if plain, err := s.seal.open(bucketAvatars, k, v); err == nil {
			if a, ok := decodeAvatar(plain); ok {
				at = unixNano(a.FetchedAt)
			}
			clear(plain)
		}
		all = append(all, aged{key: cloneBytes(k), at: at})
		return nil
	})
	slices.SortFunc(all, func(a, b aged) int {
		if c := cmp.Compare(a.at, b.at); c != 0 {
			return c
		}
		return slices.Compare(a.key, b.key)
	})
	out := make([][]byte, 0, n)
	for _, a := range all[:min(n, len(all))] {
		out = append(out, a.key)
	}
	return out
}
