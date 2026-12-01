package session

import (
	"bytes"
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

// These tests swap go-keyring's global provider, so they must not run in
// parallel with each other. keyring.MockInit is allowed only in _test.go
// files (R-KC-2, scripts/check-rules.sh).

func TestGoKeyringAdapterRoundTrip(t *testing.T) {
	keyring.MockInit()
	s := NewKeyringSecretStore(nil)
	if _, err := s.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
	if err := s.Save([]byte("blob")); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || !bytes.Equal(got, []byte("blob")) {
		t.Fatalf("got %q, %v", got, err)
	}
	k := NewKeyringCacheKeyStore(nil)
	if _, err := k.LoadOrCreate(); err != nil {
		t.Fatal(err)
	}
	if err := k.Delete(); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
}

func TestGoKeyringAdapterErrors(t *testing.T) {
	cases := map[string]struct {
		cause error
		want  error
	}{
		"unsupported platform": {keyring.ErrUnsupportedPlatform, ErrUnavailable},
		"dbus failure":         {transientErr{"dbus: connection refused"}, ErrUnavailable},
		"too big":              {keyring.ErrSetDataTooBig, ErrTooLarge},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			keyring.MockInitWithError(tc.cause)
			if _, err := NewKeyringSecretStore(nil).Load(); !errors.Is(err, tc.want) {
				t.Fatalf("load: got %v, want %v", err, tc.want)
			}
			if _, err := NewKeyringCacheKeyStore(nil).LoadOrCreate(); !errors.Is(err, tc.want) {
				t.Fatalf("cache key: got %v, want %v", err, tc.want)
			}
		})
	}
	keyring.MockInit()
}
