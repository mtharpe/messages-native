package cache

import (
	"bytes"
	"errors"
	"testing"
)

func TestSealRoundTripAndFreshNonces(t *testing.T) {
	s, err := newSealer(testKey(t))
	must(t, err)
	for _, size := range []int{0, 1, padBlock - 1, padBlock, 1000} {
		plain := bytes.Repeat([]byte{'x'}, size)
		a, err := s.seal([]byte("b"), []byte("k"), plain)
		must(t, err)
		b, err := s.seal([]byte("b"), []byte("k"), plain)
		must(t, err)
		if bytes.Equal(a[:nonceLen], b[:nonceLen]) || bytes.Equal(a, b) {
			t.Fatal("two seals reused a nonce")
		}
		if (len(a)-nonceLen-s.aead.Overhead())%padBlock != 0 {
			t.Fatalf("size %d: ciphertext not padded to %d", size, padBlock)
		}
		got, err := s.open([]byte("b"), []byte("k"), a)
		must(t, err)
		if !bytes.Equal(got, plain) {
			t.Fatalf("size %d: round trip changed the plaintext", size)
		}
	}
}

func TestSealBindsBucketAndKey(t *testing.T) {
	s, err := newSealer(testKey(t))
	must(t, err)
	sealed, err := s.seal([]byte("ab"), []byte("c"), []byte("secret"))
	must(t, err)
	for name, try := range map[string][2]string{
		"other key":            {"ab", "d"},
		"other bucket":         {"ax", "c"},
		"shifted boundary":     {"a", "bc"}, // same concatenation, different parts
		"empty bucket and key": {"", ""},
	} {
		if _, err := s.open([]byte(try[0]), []byte(try[1]), sealed); !errors.Is(err, errOpen) {
			t.Errorf("%s: got %v, want errOpen", name, err)
		}
	}
	flipped := cloneBytes(sealed)
	flipped[len(flipped)-1] ^= 1
	if _, err := s.open([]byte("ab"), []byte("c"), flipped); !errors.Is(err, errOpen) {
		t.Fatal("tampered ciphertext opened")
	}
	if _, err := s.open([]byte("ab"), []byte("c"), sealed[:5]); !errors.Is(err, errOpen) {
		t.Fatal("short value opened")
	}
}

func TestAADIsLengthPrefixed(t *testing.T) {
	if bytes.Equal(aad([]byte("ab"), []byte("c")), aad([]byte("a"), []byte("bc"))) {
		t.Fatal("aad is ambiguous")
	}
}

// R-CA-1: distinct HKDF labels give distinct subkeys, and another master key
// gives other index keys.
func TestKeySeparation(t *testing.T) {
	key := testKey(t)
	a, err := newSealer(key)
	must(t, err)
	b, err := newSealer(testKey(t))
	must(t, err)
	if bytes.Equal(a.index(16, "conv", "x"), b.index(16, "conv", "x")) {
		t.Fatal("index keys do not depend on the master key")
	}
	if bytes.Equal(a.index(16, "conv", "x"), a.index(16, "msg", "x")) {
		t.Fatal("index labels are not separated")
	}
	if bytes.Equal(a.index(16, "msg", "ab", "c"), a.index(16, "msg", "a", "bc")) {
		t.Fatal("index parts are not length-prefixed")
	}
	if bytes.Equal(a.kIdx, key) {
		t.Fatal("the index key is the master key")
	}
	if _, err := newSealer(key[:16]); err == nil {
		t.Fatal("short master key accepted")
	}
}

func TestUnpadRejectsBadPadding(t *testing.T) {
	for _, b := range [][]byte{{}, {0, 0}, {'x', 'y'}} {
		if _, ok := unpad(b); ok {
			t.Errorf("unpad(%v) accepted", b)
		}
	}
}
