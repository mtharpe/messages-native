package session

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"

	"messages-native/internal/config"
)

const canaryToken = "CANARY-TOKEN-5e1f"

func TestSecretStoreLoadWhenUnpaired(t *testing.T) {
	s := newKeyringSecretStore(newFakeBackend())
	if _, err := s.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestSecretStoreRoundTripUsesConfigNames(t *testing.T) {
	b := newFakeBackend()
	s := newKeyringSecretStore(b)
	blob := realSizeAuthData(t)
	if err := s.Save(blob); err != nil {
		t.Fatalf("save: %v", err)
	}
	stored, ok := b.get(config.KeychainService, config.KeychainSessionAccount)
	if !ok {
		t.Fatal("blob not stored under the config service/account")
	}
	if strings.Contains(stored, string(blob[:16])) {
		t.Fatal("stored value is not encoded")
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !bytes.Equal(got, blob) {
		t.Fatal("loaded blob differs")
	}
}

func TestSecretStoreSaveReplaces(t *testing.T) {
	s := newKeyringSecretStore(newFakeBackend())
	for _, blob := range [][]byte{[]byte("first"), []byte("second")} {
		if err := s.Save(blob); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Load()
	if err != nil || string(got) != "second" {
		t.Fatalf("got %q, %v; want second", got, err)
	}
}

func TestSecretStoreDeleteIsIdempotent(t *testing.T) {
	s := newKeyringSecretStore(newFakeBackend())
	if err := s.Delete(); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if err := s.Save([]byte("blob")); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete got %v, want ErrNotFound", err)
	}
}

// R-KC-3: a transient keyring error is ErrUnavailable, never ErrNotFound, and
// the store itself never deletes anything because of it.
func TestSecretStoreTransientErrorsAreUnavailable(t *testing.T) {
	cause := transientErr{msg: "org.freedesktop.Secret.Error.IsLocked " + canaryToken}
	b := newFakeBackend()
	b.put(config.KeychainService, config.KeychainSessionAccount, "kept")
	b.getErr, b.setErr, b.deleteErr = cause, cause, cause
	s := newKeyringSecretStore(b)

	_, loadErr := s.Load()
	saveErr := s.Save([]byte(canaryToken))
	deleteErr := s.Delete()
	for name, err := range map[string]error{"load": loadErr, "save": saveErr, "delete": deleteErr} {
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrNotFound) {
			t.Errorf("%s: got %v, want ErrUnavailable only", name, err)
		}
		if strings.Contains(err.Error(), canaryToken) {
			t.Errorf("%s: error quotes the backend message or blob: %q", name, err)
		}
	}
	if b.countOps("delete "+config.KeychainSessionAccount) != 1 {
		t.Fatal("store issued a delete nobody asked for")
	}
	if v, _ := b.get(config.KeychainService, config.KeychainSessionAccount); v != "kept" {
		t.Fatal("entry changed after transient errors")
	}
}

// R-KC-6: a corrupt blob is reported as ErrCorrupt without its bytes, and Load
// leaves it in place for the caller to delete.
func TestSecretStoreCorruptBlob(t *testing.T) {
	b := newFakeBackend()
	b.put(config.KeychainService, config.KeychainSessionAccount, "v1:"+canaryToken)
	s := newKeyringSecretStore(b)
	_, err := s.Load()
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v, want ErrCorrupt", err)
	}
	for _, verb := range []string{"%v", "%+v", "%s", "%q", "%#v"} {
		if out := fmt.Sprintf(verb, err); strings.Contains(out, canaryToken) {
			t.Fatalf("%s of the error quotes the blob: %s", verb, out)
		}
	}
	if b.countOps("delete "+config.KeychainSessionAccount) != 0 {
		t.Fatal("Load deleted the entry; only the caller may")
	}
}

func TestSecretStoreSaveTooLarge(t *testing.T) {
	b := newFakeBackend()
	b.setErr = keyring.ErrSetDataTooBig
	s := newKeyringSecretStore(b)
	if err := s.Save([]byte("blob")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("backend too big: got %v, want ErrTooLarge", err)
	}
	if err := s.Save(nil); !errors.Is(err, ErrEmptyBlob) {
		t.Fatalf("empty: got %v, want ErrEmptyBlob", err)
	}
}

func TestSecretStoreConcurrentUse(t *testing.T) {
	s := newKeyringSecretStore(newFakeBackend())
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Save([]byte(fmt.Sprintf("blob-%d", i)))
			_, _ = s.Load()
		}()
	}
	wg.Wait()
	if _, err := s.Load(); err != nil {
		t.Fatalf("load after concurrent saves: %v", err)
	}
}

// R-KC-1 / R-KC-2: the stores never touch the filesystem, whatever happens.
func TestStoresWriteNothingToDisk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_CACHE_HOME", home+"/cache")
	t.Setenv("XDG_DATA_HOME", home+"/data")
	t.Setenv("TMPDIR", home+"/tmp")

	ok := newFakeBackend()
	failing := newFakeBackend()
	failing.getErr, failing.setErr, failing.deleteErr = transientErr{"down"}, transientErr{"down"}, transientErr{"down"}
	for _, b := range []*fakeBackend{ok, failing} {
		s := newKeyringSecretStore(b)
		_ = s.Save([]byte(canaryToken))
		_, _ = s.Load()
		_ = s.Delete()
		k := newKeyringCacheKeyStore(b)
		_, _ = k.LoadOrCreate()
		_ = k.Delete()
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("files written under HOME: %v", entries)
	}
}
