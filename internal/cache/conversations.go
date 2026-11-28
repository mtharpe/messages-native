package cache

import (
	bolt "go.etcd.io/bbolt"

	"messages-native/internal/domain"
)

const convKeyLen = 16

// convKey is the record key of a conversation: HMAC(kIdx, convID)[:16].
func (s *boltStore) convKey(convID string) []byte { return s.seal.index(convKeyLen, "conv", convID) }

func (s *boltStore) UpsertConversations(convs []domain.Conversation) error {
	if err := checkConversations(convs); err != nil {
		return err
	}
	return s.write("upsert conversations", func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketConvs)
		for _, c := range convs {
			plain, err := marshal(fromConversation(c))
			if err != nil {
				return err
			}
			err = putSealed(s.seal, b, bucketConvs, s.convKey(c.ID), plain)
			clear(plain)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *boltStore) Conversations(limit int) ([]domain.Conversation, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	var out []domain.Conversation
	var bad [][]byte
	err := s.read("conversations", func(tx *bolt.Tx) error {
		out, bad = nil, nil
		return tx.Bucket(bucketConvs).ForEach(func(k, v []byte) error {
			c, ok := s.openConversation(k, v)
			if !ok {
				bad = append(bad, cloneBytes(k))
				return nil
			}
			out = append(out, c)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if err := s.dropBad(bucketConvs, nil, bad); err != nil {
		return nil, err
	}
	sortConversations(out)
	return out[:min(limit, len(out))], nil
}

func (s *boltStore) openConversation(k, v []byte) (domain.Conversation, bool) {
	plain, err := s.seal.open(bucketConvs, k, v)
	if err != nil {
		return domain.Conversation{}, false
	}
	defer clear(plain)
	var r conversationRecord
	if err := unmarshal(plain, &r); err != nil {
		return domain.Conversation{}, false
	}
	return r.domain(), true
}

// dropBad deletes records that failed authentication while the key-check
// passed: that record only, and the next sync rebuilds it (R-CA-6). The
// deletion marks a compaction as pending.
func (s *boltStore) dropBad(bucket, nested []byte, keys [][]byte) error {
	if len(keys) == 0 {
		return nil
	}
	return s.write("drop bad records", func(tx *bolt.Tx) error {
		b := tx.Bucket(bucket)
		if nested != nil && b != nil {
			b = b.Bucket(nested)
		}
		if b == nil {
			return nil
		}
		for _, k := range keys {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		return markCompactPending(tx, s.seal)
	})
}

// cloneBytes copies a bbolt key or value, which is only valid inside its tx.
func cloneBytes(b []byte) []byte { return append([]byte(nil), b...) }
