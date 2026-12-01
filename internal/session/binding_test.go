package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"

	"messages-native/internal/config"
)

// Two fake machine bindings (what machineid.Binding returns: 32 bytes).
var (
	machineA = bytes.Repeat([]byte{0xa1}, sha256.Size)
	machineB = bytes.Repeat([]byte{0xb2}, sha256.Size)
)

// A synced password database holds both machines' entries in one store.
func TestBoundStoresNeverCollideInASyncedStore(t *testing.T) {
	shared := newFakeBackend()
	a := newBoundKeyringSecretStore(shared, machineA)
	b := newBoundKeyringSecretStore(shared, machineB)
	blobA, blobB := []byte("CANARY-session-of-A"), []byte("CANARY-session-of-B")
	must(t, a.Save(blobA))
	must(t, b.Save(blobB))
	if a.account == b.account || a.account == config.KeychainSessionAccount {
		t.Fatalf("accounts %q and %q", a.account, b.account)
	}
	gotA, err := a.Load()
	must(t, err)
	gotB, err := b.Load()
	must(t, err)
	if !bytes.Equal(gotA, blobA) || !bytes.Equal(gotB, blobB) {
		t.Fatal("one machine read the other's session")
	}
	must(t, a.Delete())
	if _, err := b.Load(); err != nil {
		t.Fatalf("A's logout touched B's session: %v", err)
	}
}

// A blob carrying another machine's tag in this machine's account (a copied
// entry, a machine-ID clash) is foreign: never used, never deleted.
func TestForeignBlobIsRefusedAndKept(t *testing.T) {
	backend := newFakeBackend()
	a := newBoundKeyringSecretStore(backend, machineA)
	must(t, a.Save([]byte("CANARY-session-of-A")))
	stored, _ := backend.get(config.KeychainService, a.account)
	b := newBoundKeyringSecretStore(backend, machineB)
	backend.put(config.KeychainService, b.account, stored) // A's value under B's account

	blob, err := b.Load()
	if !errors.Is(err, ErrForeign) || blob != nil {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, ErrCorrupt) || errors.Is(err, ErrNotFound) {
		t.Fatal("foreign must not read as corrupt or missing: the app would delete or overwrite it")
	}
	if strings.Contains(err.Error(), "CANARY") {
		t.Fatal("the error quotes the blob")
	}
	if backend.countOps("delete "+b.account) != 0 {
		t.Fatal("Load deleted a foreign blob")
	}
}

// A session in the unbound account (saved before the binding, or from a
// machine without an ID) cannot be told from another machine's: foreign.
func TestUnboundLegacySessionIsForeignAndKept(t *testing.T) {
	backend := newFakeBackend()
	legacy := newKeyringSecretStore(backend)
	must(t, legacy.Save([]byte("CANARY-legacy")))
	bound := newBoundKeyringSecretStore(backend, machineA)
	if _, err := bound.Load(); !errors.Is(err, ErrForeign) {
		t.Fatalf("got %v, want ErrForeign", err)
	}
	must(t, bound.Delete())
	if _, ok := backend.get(config.KeychainService, config.KeychainSessionAccount); !ok {
		t.Fatal("a bound Delete removed the unbound entry")
	}
	if backend.countOps("delete "+config.KeychainSessionAccount) != 0 {
		t.Fatal("the unbound account was deleted")
	}
	// Pairing this machine saves beside it, and then this machine's own wins.
	must(t, bound.Save([]byte("CANARY-new")))
	got, err := bound.Load()
	if err != nil || string(got) != "CANARY-new" {
		t.Fatalf("after pairing: %v", err)
	}
}

func TestBoundStoreWithNothingSavedIsNotFound(t *testing.T) {
	if _, err := newBoundKeyringSecretStore(newFakeBackend(), machineA).Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

// A keyring that fails on the unbound probe is unavailable, never "gone"
// (R-KC-3).
func TestBoundProbeErrorIsUnavailable(t *testing.T) {
	backend := newFakeBackend()
	s := newBoundKeyringSecretStore(backend, machineA)
	// This machine's account reads as missing; the unbound one fails.
	backend.getErrFor = map[string]error{config.KeychainSessionAccount: errors.New("dbus down")}
	if _, err := s.Load(); !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
}

func TestBoundBlobFormat(t *testing.T) {
	backend := newFakeBackend()
	s := newBoundKeyringSecretStore(backend, machineA)
	must(t, s.Save(realSizeAuthData(t)))
	stored, _ := backend.get(config.KeychainService, s.account)
	if !strings.HasPrefix(stored, boundBlobPrefix+strings.Repeat("a1", blobTagBytes)+":") {
		t.Fatalf("bound value starts %q", stored[:min(len(stored), 40)])
	}
	if len(stored) > maxStoredLen {
		t.Fatal("the bound value is over the keychain cap")
	}
	if s.account != config.KeychainSessionAccount+"-"+strings.Repeat("a1", accountTagBytes) {
		t.Fatalf("account %q", s.account)
	}
}

func TestBoundStoreRefusesAMangledValueAsCorrupt(t *testing.T) {
	backend := newFakeBackend()
	s := newBoundKeyringSecretStore(backend, machineA)
	for _, bad := range []string{"v1:abc", "v2:short:abc", "v2:" + strings.Repeat("a1", blobTagBytes) + ":%%%", "garbage"} {
		backend.put(config.KeychainService, s.account, bad)
		if _, err := s.Load(); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("%q: got %v, want ErrCorrupt", bad, err)
		}
	}
}

func TestBoundCacheKeyAccountsDoNotCollide(t *testing.T) {
	a := NewKeyringCacheKeyStore(machineA).(*keyringCacheKeyStore)
	b := NewKeyringCacheKeyStore(machineB).(*keyringCacheKeyStore)
	unbound := NewKeyringCacheKeyStore(nil).(*keyringCacheKeyStore)
	if a.account == b.account || a.account == unbound.account || unbound.account != config.KeychainCacheKeyAccount {
		t.Fatalf("accounts %q %q %q", a.account, b.account, unbound.account)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
