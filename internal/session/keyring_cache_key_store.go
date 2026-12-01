package session

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"sync"

	"messages-native/internal/config"
)

// cacheKeyPrefix versions the stored form: "<prefix>" + base64(key).
const cacheKeyPrefix = "v1:"

// keyringCacheKeyStore keeps the cache master key in one keychain entry.
type keyringCacheKeyStore struct {
	mu      sync.Mutex
	backend backend
	service string
	account string
}

// NewKeyringCacheKeyStore returns the CacheKeyStore backed by the OS keychain,
// under config.KeychainService. binding is machineid.Binding(): with it the
// key lives in this machine's own account (R-MM-2), so a synced store never
// hands one machine another's key; nil keeps config.KeychainCacheKeyAccount.
func NewKeyringCacheKeyStore(binding []byte) CacheKeyStore {
	s := newKeyringCacheKeyStore(goKeyring{})
	if binding != nil {
		s.account = boundAccount(config.KeychainCacheKeyAccount, binding)
	}
	return s
}

func newKeyringCacheKeyStore(b backend) *keyringCacheKeyStore {
	return &keyringCacheKeyStore{
		backend: b,
		service: config.KeychainService,
		account: config.KeychainCacheKeyAccount,
	}
}

func (s *keyringCacheKeyStore) Load() (CacheKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *keyringCacheKeyStore) LoadOrCreate() (CacheKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.load()
	if !isNotFound(err) {
		return key, err // found, corrupt or unavailable: never create
	}
	return s.create()
}

func (s *keyringCacheKeyStore) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return deleteEntry(s.backend, s.service, s.account, "delete cache key")
}

func (s *keyringCacheKeyStore) load() (CacheKey, error) {
	stored, err := s.backend.Get(s.service, s.account)
	if err != nil {
		return nil, classify("load cache key", err)
	}
	key, ok := decodeCacheKey(stored)
	if !ok {
		return nil, &storeError{op: "load cache key", kind: ErrCorrupt}
	}
	return CacheKey(key), nil
}

// create writes a fresh random key and returns it only once the write
// succeeded (R-AR-2), so a key that exists only in memory is never used to
// seal data on disk. It then reads the entry back and returns what the
// keychain holds: if another process created a key at the same moment, both
// end up using the stored one. The real guard against two clients is the
// single-instance lock (R-PR-3); this only narrows the window.
func (s *keyringCacheKeyStore) create() (CacheKey, error) {
	key := make([]byte, CacheKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, &storeError{op: "create cache key", kind: ErrUnavailable}
	}
	stored := cacheKeyPrefix + base64.StdEncoding.EncodeToString(key)
	if err := s.backend.Set(s.service, s.account, stored); err != nil {
		clear(key)
		return nil, classify("create cache key", err)
	}
	clear(key)
	kept, err := s.load()
	if isNotFound(err) { // written but not readable back: not confirmed
		return nil, &storeError{op: "create cache key", kind: ErrUnavailable}
	}
	return kept, err
}

func decodeCacheKey(stored string) ([]byte, bool) {
	payload, ok := strings.CutPrefix(stored, cacheKeyPrefix)
	if !ok {
		return nil, false
	}
	key, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(key) != CacheKeySize {
		clear(key)
		return nil, false
	}
	return key, true
}

func isNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
