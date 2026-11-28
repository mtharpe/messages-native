package main

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"

	"messages-native/internal/app"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
	"messages-native/internal/session"
)

// fakeDeps runs the real Controller over the fake Messenger, with in-memory
// keyrings and a throwaway cache directory removed at exit: no network, no
// keychain, nothing left on disk (for UI work, #9).
func fakeDeps() (app.Deps, func(), error) {
	removeFakeLeftovers() // a killed run cannot clean up after itself
	dir, err := os.MkdirTemp("", fakeDirPattern+"*")
	if err != nil {
		return app.Deps{}, nil, err
	}
	inUse, err := lockFakeDir(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return app.Deps{}, nil, err
	}
	return app.Deps{
		NewMessenger: func(s domain.SessionData) domain.Messenger {
			return fake.New(fake.Options{Paired: s != nil})
		},
		Sessions:  &memorySecrets{},
		CacheKeys: &memoryKey{},
		CacheDir:  dir,
	}, func() { _ = os.RemoveAll(dir); _ = inUse.Close() }, nil
}

// fakeDirPattern names the throwaway cache directories of fake runs.
const fakeDirPattern = "messages-native-fake-"

// fakeLockName is held (flock) by the fake run that owns the directory.
const fakeLockName = ".in-use"

// lockFakeDir marks dir as used by this run for as long as the file is open.
func lockFakeDir(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, fakeLockName), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// removeFakeLeftovers deletes the cache dirs of earlier fake runs that are no
// longer running (their lock is free). They only hold a cache sealed under an
// in-memory key that died with that run.
func removeFakeLeftovers() {
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), fakeDirPattern+"*"))
	for _, dir := range old {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		if f, err := lockFakeDir(dir); err == nil { // nobody holds it
			_ = os.RemoveAll(dir)
			_ = f.Close()
		}
	}
}

// memorySecrets is a SecretStore that lives for this run only.
type memorySecrets struct {
	mu   sync.Mutex
	blob []byte
}

func (s *memorySecrets) Load() (domain.SessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blob == nil {
		return nil, session.ErrNotFound
	}
	return domain.SessionData(slices.Clone(s.blob)), nil
}

func (s *memorySecrets) Save(blob domain.SessionData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blob = slices.Clone(blob)
	return nil
}

func (s *memorySecrets) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blob = nil
	return nil
}

// memoryKey is a CacheKeyStore that lives for this run only.
type memoryKey struct {
	mu  sync.Mutex
	key []byte
}

func (k *memoryKey) Load() (session.CacheKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key == nil {
		return nil, session.ErrNotFound
	}
	return session.CacheKey(slices.Clone(k.key)), nil
}

func (k *memoryKey) LoadOrCreate() (session.CacheKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key == nil {
		k.key = make([]byte, session.CacheKeySize)
		if _, err := rand.Read(k.key); err != nil {
			k.key = nil
			return nil, session.ErrUnavailable
		}
	}
	return session.CacheKey(slices.Clone(k.key)), nil
}

func (k *memoryKey) Delete() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.key = nil
	return nil
}
