package cache

import (
	"bytes"
	"time"

	bolt "go.etcd.io/bbolt"
)

// PinState is a local pin override of one conversation (ADR §12). The phone's
// own pin is the default; an override changes it on this computer only.
type PinState int

const (
	// PinInherit: no override, the phone's pin applies.
	PinInherit PinState = iota
	// PinLocal: pinned on this computer.
	PinLocal
	// UnpinLocal: unpinned on this computer although the phone pins it.
	UnpinLocal
)

// PinOverride is one stored override.
type PinOverride struct {
	ConvID string
	State  PinState
	At     time.Time
}

// pinKeyPrefix groups the overrides in the meta bucket; the rest of the key
// is HMAC(kIdx, convID), so no ID appears in clear.
var pinKeyPrefix = []byte("pin/")

const pinHashLen = 16

func (s *boltStore) pinKey(convID string) []byte {
	return append(append([]byte(nil), pinKeyPrefix...), s.seal.index(pinHashLen, "pin", convID)...)
}

func (s *boltStore) PinOverrides() ([]PinOverride, error) {
	var out []PinOverride
	var bad [][]byte
	err := s.read("pins", func(tx *bolt.Tx) error {
		out, bad = nil, nil
		return s.eachPin(tx, func(k []byte, o PinOverride, ok bool) {
			if !ok {
				bad = append(bad, cloneBytes(k))
				return
			}
			out = append(out, o)
		})
	})
	if err != nil {
		return nil, err
	}
	// A damaged override only loses that local pin: drop it (R-CA-6).
	if err := s.dropBad(bucketMeta, nil, bad); err != nil {
		return nil, err
	}
	return out, nil
}

// eachPin calls fn for every override record; ok is false for one that does
// not open (tampered or damaged).
func (s *boltStore) eachPin(tx *bolt.Tx, fn func(k []byte, o PinOverride, ok bool)) error {
	c := tx.Bucket(bucketMeta).Cursor()
	for k, v := c.Seek(pinKeyPrefix); k != nil && bytes.HasPrefix(k, pinKeyPrefix); k, v = c.Next() {
		plain, err := s.seal.open(bucketMeta, k, v)
		if err != nil {
			fn(k, PinOverride{}, false)
			continue
		}
		var r pinRecord
		err = unmarshal(plain, &r)
		clear(plain)
		if err != nil {
			fn(k, PinOverride{}, false)
			continue
		}
		state := UnpinLocal
		if r.Pin {
			state = PinLocal
		}
		fn(k, PinOverride{ConvID: r.ConvID, State: state, At: fromUnixNano(r.At)}, true)
	}
	return nil
}

// dropOrphanPins removes overrides whose conversation is no longer cached
// (evicted beyond the caps), so they cannot pile up or keep a trace of an
// old conversation. It runs with eviction.
func (s *boltStore) dropOrphanPins(tx *bolt.Tx) error {
	convs, meta := tx.Bucket(bucketConvs), tx.Bucket(bucketMeta)
	var orphans [][]byte
	if err := s.eachPin(tx, func(k []byte, o PinOverride, ok bool) {
		if !ok || convs.Get(s.convKey(o.ConvID)) == nil {
			orphans = append(orphans, cloneBytes(k))
		}
	}); err != nil {
		return err
	}
	for _, k := range orphans {
		if err := meta.Delete(k); err != nil {
			return err
		}
	}
	return nil
}

func (s *boltStore) SetPinOverride(convID string, state PinState, at time.Time) error {
	if err := checkID("conversation ID", convID); err != nil {
		return err
	}
	if state != PinInherit && state != PinLocal && state != UnpinLocal {
		return invalid("pin state")
	}
	return s.write("set pin", func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		key := s.pinKey(convID)
		if state == PinInherit {
			if meta.Get(key) == nil {
				return nil
			}
			if err := meta.Delete(key); err != nil {
				return err
			}
			return markCompactPending(tx, s.seal)
		}
		plain, err := marshal(pinRecord{ConvID: convID, Pin: state == PinLocal, At: unixNano(at)})
		if err != nil {
			return err
		}
		defer clear(plain)
		return putSealed(s.seal, meta, bucketMeta, key, plain)
	})
}
