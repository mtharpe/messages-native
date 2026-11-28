//go:build keychain_live

package session

import (
	"bytes"
	"errors"
	"testing"

	"messages-native/internal/config"
)

// Live round trip against the real OS keychain, run by the macOS CI job (#15)
// on a temporary keychain: `go test -tags keychain_live ./internal/session`.
// It checks that a real-size AuthData fits go-keyring's darwin limit
// (ADR §3.9, R-KC-7). It uses its own service name, so it never touches the
// app's real entries, and it deletes what it wrote.
const liveService = config.KeychainService + ".test"

func TestLiveKeychainRoundTrip(t *testing.T) {
	sessions := newKeyringSecretStore(goKeyring{})
	sessions.service = liveService
	keys := newKeyringCacheKeyStore(goKeyring{})
	keys.service = liveService
	t.Cleanup(func() {
		_ = sessions.Delete()
		_ = keys.Delete()
	})

	blob := realSizeAuthData(t)
	if err := sessions.Save(blob); err != nil {
		t.Fatalf("save a real-size AuthData (%d bytes): %v", len(blob), err)
	}
	got, err := sessions.Load()
	if err != nil || !bytes.Equal(got, blob) {
		t.Fatalf("load: %v (equal=%v)", err, bytes.Equal(got, blob))
	}
	key, err := keys.LoadOrCreate()
	if err != nil || len(key) != CacheKeySize {
		t.Fatalf("cache key: %v", err)
	}
	again, err := keys.Load()
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("cache key reload: %v", err)
	}
	if err := sessions.Delete(); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := sessions.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: got %v, want ErrNotFound", err)
	}
}
