package session

import (
	"sync"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// keyringSecretStore keeps the session blob in one keychain entry.
// The mutex serialises Save (on every token refresh) against Load/Delete.
// With a machine binding (R-MM-2) the entry is this machine's own account
// and the blob carries the binding tag; without one (no machine ID) it is
// the unbound account of earlier builds.
type keyringSecretStore struct {
	mu      sync.Mutex
	backend backend
	service string
	account string
	tag     []byte // binding tag, nil when unbound
}

// NewKeyringSecretStore returns the SecretStore backed by the OS keychain,
// under config.KeychainService. binding is machineid.Binding(); nil keeps the
// unbound account config.KeychainSessionAccount.
func NewKeyringSecretStore(binding []byte) SecretStore {
	if binding == nil {
		return newKeyringSecretStore(goKeyring{})
	}
	return newBoundKeyringSecretStore(goKeyring{}, binding)
}

func newKeyringSecretStore(b backend) *keyringSecretStore {
	return &keyringSecretStore{
		backend: b,
		service: config.KeychainService,
		account: config.KeychainSessionAccount,
	}
}

func newBoundKeyringSecretStore(b backend, binding []byte) *keyringSecretStore {
	return &keyringSecretStore{
		backend: b,
		service: config.KeychainService,
		account: boundAccount(config.KeychainSessionAccount, binding),
		tag:     bindingTag(binding),
	}
}

func (s *keyringSecretStore) Load() (domain.SessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.backend.Get(s.service, s.account)
	if err != nil {
		err = classify("load session", err)
		if s.tag != nil && isNotFound(err) {
			return nil, s.probeUnbound()
		}
		return nil, err
	}
	var blob []byte
	if s.tag == nil {
		blob, err = decodeBlob(stored)
	} else {
		blob, err = decodeBoundBlob(stored, s.tag)
	}
	if err != nil {
		return nil, &storeError{op: "load session", kind: err}
	}
	return domain.SessionData(blob), nil
}

// probeUnbound looks, without reading it into use, for a session in the
// unbound account: one saved before the binding, or copied from a machine
// that had no machine ID. Neither can be told from another machine's, so it
// is foreign: never used, never deleted (R-MM-2). Nothing there: not found.
func (s *keyringSecretStore) probeUnbound() error {
	_, err := s.backend.Get(s.service, config.KeychainSessionAccount)
	switch err = classify("load session", err); {
	case err == nil:
		return &storeError{op: "load session", kind: ErrForeign}
	case isNotFound(err):
		return &storeError{op: "load session", kind: ErrNotFound}
	default:
		return err // unavailable: never read as "gone" (R-KC-3)
	}
}

func (s *keyringSecretStore) Save(blob domain.SessionData) error {
	encoded, err := encodeBlob(blob)
	if err == nil && s.tag != nil {
		encoded, err = bindEncoded(encoded, s.tag)
	}
	if err != nil {
		return &storeError{op: "save session", kind: err}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return classify("save session", s.backend.Set(s.service, s.account, encoded))
}

func (s *keyringSecretStore) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return deleteEntry(s.backend, s.service, s.account, "delete session")
}

// deleteEntry removes one keychain entry; a missing entry counts as deleted.
func deleteEntry(b backend, service, account, op string) error {
	err := classify(op, b.Delete(service, account))
	if isNotFound(err) {
		return nil
	}
	return err
}
