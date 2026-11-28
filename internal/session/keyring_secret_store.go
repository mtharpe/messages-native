package session

import (
	"sync"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// keyringSecretStore keeps the session blob in one keychain entry.
// The mutex serialises Save (on every token refresh) against Load/Delete.
type keyringSecretStore struct {
	mu      sync.Mutex
	backend backend
	service string
	account string
}

// NewKeyringSecretStore returns the SecretStore backed by the OS keychain,
// under config.KeychainService / config.KeychainSessionAccount.
func NewKeyringSecretStore() SecretStore {
	return newKeyringSecretStore(goKeyring{})
}

func newKeyringSecretStore(b backend) *keyringSecretStore {
	return &keyringSecretStore{
		backend: b,
		service: config.KeychainService,
		account: config.KeychainSessionAccount,
	}
}

func (s *keyringSecretStore) Load() (domain.SessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.backend.Get(s.service, s.account)
	if err != nil {
		return nil, classify("load session", err)
	}
	blob, err := decodeBlob(stored)
	if err != nil {
		return nil, &storeError{op: "load session", kind: err}
	}
	return domain.SessionData(blob), nil
}

func (s *keyringSecretStore) Save(blob domain.SessionData) error {
	encoded, err := encodeBlob(blob)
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
