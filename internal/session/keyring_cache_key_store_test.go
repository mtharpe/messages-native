package session

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"messages-native/internal/config"
)

func TestCacheKeyCreatedOnceAndReused(t *testing.T) {
	b := newFakeBackend()
	s := newKeyringCacheKeyStore(b)
	if _, err := s.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load before create: got %v, want ErrNotFound", err)
	}
	first, err := s.LoadOrCreate()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(first) != CacheKeySize || bytes.Equal(first, make([]byte, CacheKeySize)) {
		t.Fatalf("bad key: %d bytes", len(first))
	}
	again, err := s.LoadOrCreate()
	if err != nil || !bytes.Equal(again, first) {
		t.Fatalf("second LoadOrCreate returned another key (%v)", err)
	}
	loaded, err := s.Load()
	if err != nil || !bytes.Equal(loaded, first) {
		t.Fatalf("Load returned another key (%v)", err)
	}
	if b.countOps("set "+config.KeychainCacheKeyAccount) != 1 {
		t.Fatal("key written more than once")
	}
}

func TestCacheKeysAreRandomAndSeparateFromSession(t *testing.T) {
	b := newFakeBackend()
	if err := newKeyringSecretStore(b).Save([]byte("session")); err != nil {
		t.Fatal(err)
	}
	k1, err := newKeyringCacheKeyStore(b).LoadOrCreate()
	if err != nil {
		t.Fatal(err)
	}
	k2, err := newKeyringCacheKeyStore(newFakeBackend()).LoadOrCreate()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(k1, k2) {
		t.Fatal("two fresh keys are equal")
	}
	if _, ok := b.get(config.KeychainService, config.KeychainSessionAccount); !ok {
		t.Fatal("creating the cache key touched the session entry")
	}
	if err := newKeyringCacheKeyStore(b).Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := newKeyringSecretStore(b).Load(); err != nil {
		t.Fatalf("shredding the cache key removed the session: %v", err)
	}
}

// F7: a transient keyring error must never look like "key gone" and must never
// create a new key over the existing one.
func TestCacheKeyTransientLoadNeverCreates(t *testing.T) {
	b := newFakeBackend()
	b.put(config.KeychainService, config.KeychainCacheKeyAccount, "v1:"+base64.StdEncoding.EncodeToString(make([]byte, CacheKeySize)))
	b.getErr = transientErr{"org.freedesktop.DBus.Error.ServiceUnknown"}
	s := newKeyringCacheKeyStore(b)
	for name, call := range map[string]func() (CacheKey, error){"Load": s.Load, "LoadOrCreate": s.LoadOrCreate} {
		key, err := call()
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrNotFound) || key != nil {
			t.Fatalf("%s: got key=%v err=%v, want ErrUnavailable only", name, key != nil, err)
		}
	}
	if b.countOps("set "+config.KeychainCacheKeyAccount) != 0 {
		t.Fatal("a key was written while the keyring was unavailable")
	}
}

// R-AR-2: the key is returned only after a successful keychain write.
func TestCacheKeyNotReturnedWhenWriteFails(t *testing.T) {
	b := newFakeBackend()
	b.setErr = transientErr{"prompt dismissed"}
	key, err := newKeyringCacheKeyStore(b).LoadOrCreate()
	if !errors.Is(err, ErrUnavailable) || key != nil {
		t.Fatalf("got key=%v err=%v, want no key and ErrUnavailable", key != nil, err)
	}
}

func TestCacheKeyCorruptIsReportedNotOverwritten(t *testing.T) {
	cases := map[string]string{
		"no prefix":  base64.StdEncoding.EncodeToString(make([]byte, CacheKeySize)),
		"short key":  "v1:" + base64.StdEncoding.EncodeToString(make([]byte, 16)),
		"bad base64": "v1:not base64!",
	}
	for name, stored := range cases {
		t.Run(name, func(t *testing.T) {
			b := newFakeBackend()
			b.put(config.KeychainService, config.KeychainCacheKeyAccount, stored)
			key, err := newKeyringCacheKeyStore(b).LoadOrCreate()
			if !errors.Is(err, ErrCorrupt) || key != nil {
				t.Fatalf("got key=%v err=%v, want ErrCorrupt", key != nil, err)
			}
			if v, _ := b.get(config.KeychainService, config.KeychainCacheKeyAccount); v != stored {
				t.Fatal("corrupt key overwritten; the caller must wipe first")
			}
		})
	}
}

func TestCacheKeyDelete(t *testing.T) {
	b := newFakeBackend()
	s := newKeyringCacheKeyStore(b)
	if err := s.Delete(); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if _, err := s.LoadOrCreate(); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete got %v, want ErrNotFound", err)
	}
	b.deleteErr = transientErr{"locked"}
	if err := s.Delete(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("failed shred: got %v, want ErrUnavailable reported (R-CA-7)", err)
	}
}

// Two creators racing: the key returned is the one the keychain kept.
func TestCacheKeyCreateReturnsStoredKey(t *testing.T) {
	winner := bytes.Repeat([]byte{7}, CacheKeySize)
	b := newFakeBackend()
	b.raceValue = "v1:" + base64.StdEncoding.EncodeToString(winner)
	key, err := newKeyringCacheKeyStore(b).LoadOrCreate()
	if err != nil || !bytes.Equal(key, winner) {
		t.Fatalf("got %v, want the stored key", err)
	}
}

func TestCacheKeyIsRedacted(t *testing.T) {
	key := CacheKey(bytes.Repeat([]byte("K"), CacheKeySize))
	for _, verb := range []string{"%v", "%+v", "%s", "%q", "%x", "%#v"} {
		if out := fmt.Sprintf(verb, key); out != "[redacted]" {
			t.Errorf("%s printed %q", verb, out)
		}
	}
	if out, _ := json.Marshal(struct{ K CacheKey }{key}); bytes.Contains(out, []byte("KKKK")) {
		t.Errorf("json leaked the key: %s", out)
	}
}
