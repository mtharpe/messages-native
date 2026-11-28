package session

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

// backend is the raw keychain: one string value per (service, account).
// The production implementation is goKeyring; tests inject a fake.
type backend interface {
	Get(service, account string) (string, error)
	Set(service, account, value string) error
	Delete(service, account string) error
}

// goKeyring talks to the OS keychain through zalando/go-keyring
// (Secret Service over D-Bus on Linux, Keychain on macOS).
type goKeyring struct{}

func (goKeyring) Get(service, account string) (string, error) {
	return keyring.Get(service, account)
}

func (goKeyring) Set(service, account, value string) error {
	return keyring.Set(service, account, value)
}

func (goKeyring) Delete(service, account string) error {
	return keyring.Delete(service, account)
}

// classify maps a backend error onto the package errors. Anything that is
// not a definite "not found" or "too big" is ErrUnavailable: a locked keyring,
// a declined prompt, D-Bus down or an unsupported platform must never be read
// as "the entry is gone" (docs/security.md R-KC-3, security F7).
func classify(op string, err error) error {
	if err == nil {
		return nil
	}
	kind := ErrUnavailable
	switch {
	case errors.Is(err, keyring.ErrNotFound):
		kind = ErrNotFound
	case errors.Is(err, keyring.ErrSetDataTooBig):
		kind = ErrTooLarge
	}
	return &storeError{op: op, kind: kind, causeType: fmt.Sprintf("%T", err)}
}
