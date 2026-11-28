package cache

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// Labels and sizes of the cache crypto (docs/architecture.md §11.2, R-CA-1/2).
const (
	aadDomain   = "dev.messagesnative.app/cache/v1"
	infoEnc     = aadDomain + "/enc"
	infoIdx     = aadDomain + "/idx"
	masterLen   = 32
	subkeyLen   = 32
	nonceLen    = 12
	padBlock    = 32   // R-CA-12: plaintexts are padded to a multiple of this
	padMarker   = 0x80 // ISO/IEC 7816-4 padding: marker byte then zeros
	lengthBytes = 4
)

// errOpen is a record that fails authentication (tampered, moved or swapped).
var errOpen = errors.New("record authentication failed")

// sealer holds the two subkeys derived from the master key. It never keeps
// the master key itself.
type sealer struct {
	aead cipher.AEAD
	kIdx []byte
}

func newSealer(master []byte) (*sealer, error) {
	if len(master) != masterLen {
		return nil, fmt.Errorf("cache key must be %d bytes", masterLen)
	}
	kEnc, err := hkdf.Key(sha256.New, master, nil, infoEnc, subkeyLen)
	if err != nil {
		return nil, err
	}
	defer clear(kEnc)
	kIdx, err := hkdf.Key(sha256.New, master, nil, infoIdx, subkeyLen)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(kEnc)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead: aead, kIdx: kIdx}, nil
}

// destroy drops the index key (best effort; the AES schedule is not reachable).
func (s *sealer) destroy() {
	clear(s.kIdx)
	s.aead = nil
}

// seal encrypts plaintext bound to (bucket, key): nonce ‖ ciphertext.
func (s *sealer) seal(bucket, key, plaintext []byte) ([]byte, error) {
	nonce := make([]byte, nonceLen, nonceLen+len(plaintext)+padBlock+s.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	padded := pad(plaintext)
	defer clear(padded)
	return s.aead.Seal(nonce, nonce, padded, aad(bucket, key)), nil
}

// open reverses seal; any mismatch of bucket, key or bytes is errOpen.
func (s *sealer) open(bucket, key, sealed []byte) ([]byte, error) {
	if len(sealed) < nonceLen+s.aead.Overhead() {
		return nil, errOpen
	}
	padded, err := s.aead.Open(nil, sealed[:nonceLen], sealed[nonceLen:], aad(bucket, key))
	if err != nil {
		return nil, errOpen
	}
	plain, ok := unpad(padded)
	if !ok {
		clear(padded)
		return nil, errOpen
	}
	return plain, nil
}

// index returns HMAC(kIdx, label ‖ parts…)[:n], each part length-prefixed,
// so record keys reveal no ID (R-CA-3).
func (s *sealer) index(n int, label string, parts ...string) []byte {
	mac := hmac.New(sha256.New, s.kIdx)
	writePrefixed(mac, []byte(label))
	for _, p := range parts {
		writePrefixed(mac, []byte(p))
	}
	return mac.Sum(nil)[:n]
}

// aad = len ‖ domain ‖ len ‖ bucket ‖ len ‖ key (R-CA-2): no two distinct
// (bucket, key) pairs produce the same bytes.
func aad(bucket, key []byte) []byte {
	out := make([]byte, 0, 3*lengthBytes+len(aadDomain)+len(bucket)+len(key))
	for _, part := range [][]byte{[]byte(aadDomain), bucket, key} {
		out = binary.BigEndian.AppendUint32(out, uint32(len(part)))
		out = append(out, part...)
	}
	return out
}

type byteWriter interface{ Write([]byte) (int, error) }

func writePrefixed(w byteWriter, b []byte) {
	var n [lengthBytes]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(b)))
	_, _ = w.Write(n[:])
	_, _ = w.Write(b)
}

func pad(b []byte) []byte {
	size := (len(b)/padBlock + 1) * padBlock
	out := make([]byte, size)
	copy(out, b)
	out[len(b)] = padMarker
	return out
}

func unpad(b []byte) ([]byte, bool) {
	for i := len(b) - 1; i >= 0; i-- {
		switch b[i] {
		case 0:
			continue
		case padMarker:
			return b[:i], true
		default:
			return nil, false
		}
	}
	return nil, false
}
