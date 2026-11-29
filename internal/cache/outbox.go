package cache

import (
	"encoding/binary"

	bolt "go.etcd.io/bbolt"

	"messages-native/internal/domain"
)

// Outbox records are keyed by a big-endian sequence number, so a cursor
// returns them in FIFO order. The outbox is small (a few queued messages), so
// finding an item by ID scans and opens every record.

func (s *boltStore) EnqueueOutbox(item domain.OutboxItem) error {
	if err := checkOutboxItem(item); err != nil {
		return err
	}
	return s.write("enqueue outbox", func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketOutbox)
		key, err := s.findOutbox(b, item.ID)
		if err != nil {
			return err
		}
		if key == nil {
			seq, err := b.NextSequence()
			if err != nil {
				return err
			}
			key = binary.BigEndian.AppendUint64(nil, seq)
		}
		plain, err := marshal(fromOutbox(item))
		if err != nil {
			return err
		}
		defer clear(plain)
		return putSealed(s.seal, b, bucketOutbox, key, plain)
	})
}

func (s *boltStore) Outbox() ([]domain.OutboxItem, error) {
	var out []domain.OutboxItem
	var bad [][]byte
	err := s.read("outbox", func(tx *bolt.Tx) error {
		out, bad = nil, nil
		return tx.Bucket(bucketOutbox).ForEach(func(k, v []byte) error {
			item, ok := s.openOutbox(k, v)
			if !ok {
				bad = append(bad, cloneBytes(k))
				return nil
			}
			out = append(out, item)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if err := s.dropBad(bucketOutbox, nil, bad); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *boltStore) RemoveOutbox(id string) error {
	if err := checkID("outbox ID", id); err != nil {
		return err
	}
	return s.write("remove outbox", func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketOutbox)
		key, err := s.findOutbox(b, id)
		if err != nil || key == nil {
			return err
		}
		// No compaction mark: an item leaves the outbox when it was sent, and
		// its text lives on in the message record, so the stale ciphertext
		// reveals nothing new. Deleting an UNSENT message goes through
		// DeleteMessage too, which does mark one (R-CA-8). Marking here would
		// compact the whole file after every send (#16).
		return b.Delete(key)
	})
}

// findOutbox returns the key of the item with that ID, or nil.
func (s *boltStore) findOutbox(b *bolt.Bucket, id string) ([]byte, error) {
	var found []byte
	err := b.ForEach(func(k, v []byte) error {
		if item, ok := s.openOutbox(k, v); ok && item.ID == id {
			found = cloneBytes(k)
		}
		return nil
	})
	return found, err
}

func (s *boltStore) openOutbox(k, v []byte) (domain.OutboxItem, bool) {
	plain, err := s.seal.open(bucketOutbox, k, v)
	if err != nil {
		return domain.OutboxItem{}, false
	}
	defer clear(plain)
	var r outboxRecord
	if err := unmarshal(plain, &r); err != nil {
		return domain.OutboxItem{}, false
	}
	return r.domain(), true
}
