//go:build unix

package harden

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"messages-native/internal/config"
)

// ErrAlreadyRunning: another instance of the app holds the lock (R-PR-3).
// Two clients refreshing the same session race each other and can get the
// device unpaired, so the second one must exit.
var ErrAlreadyRunning = errors.New("another instance is running")

// lockFileMode: the lock file is private and empty.
const lockFileMode = 0o600

// InstanceLock is held for the life of the process.
type InstanceLock struct{ file *os.File }

// LockInstance takes the per-user lock. It tries $XDG_RUNTIME_DIR (Linux),
// then the temp dir (per-user $TMPDIR on macOS), then the user-owned cache
// directory, and skips a location that fails or holds a lock file planted by
// another user (a shared /tmp must not let anyone block or fake our lock).
// The caller must not start without the lock (R-PR-3).
func LockInstance() (*InstanceLock, error) {
	var lastErr error
	for _, dir := range lockDirs() {
		lock, err := lockAt(dir)
		if err == nil || errors.Is(err, ErrAlreadyRunning) {
			return lock, err
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("instance lock: no usable directory")
	}
	return nil, lastErr
}

func lockDirs() []string {
	var dirs []string
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		dirs = append(dirs, dir)
	}
	dirs = append(dirs, os.TempDir())
	if dir, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, dir)
	}
	return dirs
}

// errNotOurs: the lock file exists but is not a regular file owned by us.
var errNotOurs = errors.New("instance lock: file not owned by this user")

func lockAt(dir string) (*InstanceLock, error) {
	name := filepath.Join(dir, lockName())
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, lockFileMode)
	if err != nil {
		return nil, fmt.Errorf("instance lock: %w", errors.Unwrap(err)) // the errno, not the path
	}
	if !ownedRegularFile(f) {
		_ = f.Close()
		return nil, errNotOurs
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("instance lock: %w", err)
	}
	return &InstanceLock{file: f}, nil
}

// ownedRegularFile checks the opened handle (no race with the path).
func ownedRegularFile(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

func lockName() string { return fmt.Sprintf("%s-%d.lock", config.AppID, os.Getuid()) }

// Release drops the lock (also done by the OS when the process exits).
func (l *InstanceLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
