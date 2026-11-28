package cache

import (
	"bytes"
	"encoding/binary"
	"time"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/domain"
)

// A message record key is big-endian ms timestamp ‖ HMAC(kIdx, msgID)[:8], so
// a cursor walks a thread in time order without decrypting (ADR §11.3). The
// index bucket maps HMAC(kIdx, msgID)[:16] to the sealed convKey ‖ record key.
const (
	timeKeyLen   = 8
	msgHashLen   = 8
	recordKeyLen = timeKeyLen + msgHashLen
	msgIdxLen    = 16
)

// messagesBucketID is the AAD bucket part of a conversation's messages.
func messagesBucketID(convKey []byte) []byte {
	return append(append([]byte(nil), bucketMessages...), append([]byte("/"), convKey...)...)
}

func (s *boltStore) msgIndexKey(convID, msgID string) []byte {
	return s.seal.index(msgIdxLen, "msg", convID, msgID)
}

func (s *boltStore) recordKey(convID, msgID string, ts time.Time) []byte {
	key := binary.BigEndian.AppendUint64(make([]byte, 0, recordKeyLen), millis(ts))
	return append(key, s.seal.index(msgHashLen, "msgkey", convID, msgID)...)
}

// millis clamps times before 1970 to 0 so the key stays ordered.
func millis(t time.Time) uint64 {
	if ms := t.UnixMilli(); ms > 0 {
		return uint64(ms)
	}
	return 0
}

func (s *boltStore) UpsertMessages(convID string, msgs []domain.Message) error {
	msgs, err := checkMessages(convID, msgs)
	if err != nil {
		return err
	}
	return s.write("upsert messages", func(tx *bolt.Tx) error {
		for _, m := range msgs {
			if err := s.putMessage(tx, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// putMessage stores m and its index entry, removing the old record when the
// timestamp (and so the record key) changed.
func (s *boltStore) putMessage(tx *bolt.Tx, m domain.Message) error {
	ck := s.convKey(m.ConvID)
	mb, err := tx.Bucket(bucketMessages).CreateBucketIfNotExists(ck)
	if err != nil {
		return err
	}
	idx := tx.Bucket(bucketMsgIndex)
	ik := s.msgIndexKey(m.ConvID, m.ID)
	rk := s.recordKey(m.ConvID, m.ID, m.Timestamp)
	if old, ok := s.lookup(idx, ik); ok && !bytes.Equal(old, rk) {
		if err := mb.Delete(old); err != nil {
			return err
		}
	}
	plain, err := marshal(fromMessage(m))
	if err != nil {
		return err
	}
	defer clear(plain)
	if err := putSealed(s.seal, mb, messagesBucketID(ck), rk, plain); err != nil {
		return err
	}
	return putSealed(s.seal, idx, bucketMsgIndex, ik, append(cloneBytes(ck), rk...))
}

// lookup returns the record key an index entry points at.
func (s *boltStore) lookup(idx *bolt.Bucket, ik []byte) ([]byte, bool) {
	v, err := getSealed(s.seal, idx, bucketMsgIndex, ik)
	if err != nil || len(v) != convKeyLen+recordKeyLen {
		return nil, false
	}
	return v[convKeyLen:], true
}

func (s *boltStore) Messages(convID string, before *domain.MessageRef, limit int) ([]domain.Message, error) {
	if err := checkPage(convID, before, false, limit); err != nil {
		return nil, err
	}
	ck := s.convKey(convID)
	var out []domain.Message
	var bad [][]byte
	err := s.read("messages", func(tx *bolt.Tx) error {
		out, bad = nil, nil
		mb := tx.Bucket(bucketMessages).Bucket(ck)
		if mb == nil {
			return nil
		}
		c := mb.Cursor()
		for k, v := s.seekBefore(c, convID, before); k != nil && len(out) < limit; k, v = c.Prev() {
			m, ok := s.openMessage(ck, k, v)
			if !ok {
				bad = append(bad, cloneBytes(k))
				continue
			}
			out = append(out, m)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.dropBad(bucketMessages, ck, bad); err != nil {
		return nil, err
	}
	return out, nil
}

// seekBefore positions c on the newest record whose key sorts strictly
// before the cursor's record key (ms timestamp ‖ HMAC of its ID), or on the
// last record when there is no cursor. The key order is the page order, so the
// cursor is exact even when several messages share a timestamp.
func (s *boltStore) seekBefore(c *bolt.Cursor, convID string, before *domain.MessageRef) ([]byte, []byte) {
	if before == nil {
		return c.Last()
	}
	if k, _ := c.Seek(s.recordKey(convID, before.ID, before.Timestamp)); k == nil {
		return c.Last()
	}
	return c.Prev()
}

func (s *boltStore) Newer(convID string, after *domain.MessageRef, limit int) ([]domain.Message, error) {
	if err := checkPage(convID, after, true, limit); err != nil {
		return nil, err
	}
	ck := s.convKey(convID)
	start := s.recordKey(convID, after.ID, after.Timestamp)
	var out []domain.Message
	var bad [][]byte
	err := s.read("newer messages", func(tx *bolt.Tx) error {
		out, bad = nil, nil
		mb := tx.Bucket(bucketMessages).Bucket(ck)
		if mb == nil {
			return nil
		}
		c := mb.Cursor()
		k, v := c.Seek(start)
		if k != nil && bytes.Equal(k, start) {
			k, v = c.Next() // exclusive cursor
		}
		for ; k != nil && len(out) < limit; k, v = c.Next() {
			m, ok := s.openMessage(ck, k, v)
			if !ok {
				bad = append(bad, cloneBytes(k))
				continue
			}
			out = append(out, m)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.dropBad(bucketMessages, ck, bad); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *boltStore) openMessage(ck, k, v []byte) (domain.Message, bool) {
	plain, err := s.seal.open(messagesBucketID(ck), k, v)
	if err != nil {
		return domain.Message{}, false
	}
	defer clear(plain)
	var r messageRecord
	if err := unmarshal(plain, &r); err != nil {
		return domain.Message{}, false
	}
	return r.domain(), true
}

func (s *boltStore) Message(convID, msgID string) (domain.Message, bool, error) {
	if err := checkID("conversation ID", convID); err != nil {
		return domain.Message{}, false, err
	}
	if err := checkID("message ID", msgID); err != nil {
		return domain.Message{}, false, err
	}
	var m domain.Message
	var found bool
	err := s.read("message", func(tx *bolt.Tx) error {
		ck := s.convKey(convID)
		rk, ok := s.lookup(tx.Bucket(bucketMsgIndex), s.msgIndexKey(convID, msgID))
		mb := tx.Bucket(bucketMessages).Bucket(ck)
		if !ok || mb == nil {
			return nil
		}
		if v := mb.Get(rk); v != nil {
			m, found = s.openMessage(ck, rk, v)
		}
		return nil
	})
	return m, found, err
}

func (s *boltStore) ReplaceTmpID(convID, tmpID, realID string) error {
	for what, v := range map[string]string{"conversation ID": convID, "tmp ID": tmpID, "message ID": realID} {
		if err := checkID(what, v); err != nil {
			return err
		}
	}
	if tmpID == realID {
		return nil
	}
	return s.write("replace tmp ID", func(tx *bolt.Tx) error {
		ck := s.convKey(convID)
		mb := tx.Bucket(bucketMessages).Bucket(ck)
		idx := tx.Bucket(bucketMsgIndex)
		tmpKey := s.msgIndexKey(convID, tmpID)
		rk, ok := s.lookup(idx, tmpKey)
		if mb == nil || !ok {
			return nil
		}
		m, found := s.openMessage(ck, rk, mb.Get(rk))
		if err := mb.Delete(rk); err != nil {
			return err
		}
		if err := idx.Delete(tmpKey); err != nil {
			return err
		}
		if _, exists := s.lookup(idx, s.msgIndexKey(convID, realID)); exists || !found {
			return nil
		}
		m.ID, m.TmpID = realID, tmpID
		return s.putMessage(tx, m)
	})
}

func (s *boltStore) DeleteMessage(convID, msgID string) error {
	if err := checkID("conversation ID", convID); err != nil {
		return err
	}
	if err := checkID("message ID", msgID); err != nil {
		return err
	}
	return s.write("delete message", func(tx *bolt.Tx) error {
		idx := tx.Bucket(bucketMsgIndex)
		ik := s.msgIndexKey(convID, msgID)
		rk, ok := s.lookup(idx, ik)
		if !ok {
			return nil
		}
		if mb := tx.Bucket(bucketMessages).Bucket(s.convKey(convID)); mb != nil {
			if err := mb.Delete(rk); err != nil {
				return err
			}
		}
		if err := idx.Delete(ik); err != nil {
			return err
		}
		return markCompactPending(tx, s.seal)
	})
}
