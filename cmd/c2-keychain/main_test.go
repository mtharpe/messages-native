package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestAccountsMatchMachineBindingFixture(t *testing.T) {
	mac := hmac.New(sha256.New, []byte("dev.messagesnative.app/machine/v1"))
	_, _ = mac.Write([]byte("0123456789abcdef0123456789abcdef"))
	want := []string{
		"session-3dcb14282e089d20",
		"cache-key-3dcb14282e089d20",
		"session", "cache-key",
	}
	if got := keychainAccounts(mac.Sum(nil)); !reflect.DeepEqual(got, want) {
		t.Fatalf("account names = %v, want %v", got, want)
	}
}

func TestCountEntryDistinguishesMissingFromUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		value     string
		err       error
		wantCount int
		wantError bool
	}{
		{"found", "v1:abcd", nil, 7, false},
		{"missing", "", keyring.ErrNotFound, 0, false},
		{"locked", "", errors.New("keyring locked"), 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count, err := countEntry(func(service, account string) (string, error) {
				if service != "dev.messagesnative.app" || account != "session" {
					t.Fatal("wrong keychain entry")
				}
				return tc.value, tc.err
			}, "session")
			if count != tc.wantCount || (err != nil) != tc.wantError {
				t.Fatalf("count = %d, error = %v", count, err)
			}
		})
	}
}
