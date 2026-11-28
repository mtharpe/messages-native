//go:build unix

package cache

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"messages-native/internal/config"
)

// Modes required by docs/security.md R-CA-4.
const (
	dirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
	// groupOtherBits are the permission bits that must be clear.
	groupOtherBits fs.FileMode = 0o077
	// compactPrefix names compaction temp files, so leftovers can be found.
	compactPrefix = config.CacheFileName + ".compact-"
	// minPagesInFile: bbolt needs at least two meta pages; anything shorter is
	// a truncated file that bbolt reports with an untyped error.
	minPagesInFile = 2
)

// DefaultDir returns os.UserCacheDir()/messages-native.
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", errClass("locate", ErrCacheUnavailable)
	}
	return filepath.Join(base, config.CacheDirName), nil
}

// Exists reports whether a cache file is present in dir. With ErrNotFound
// from the key store, a present file means "wipe" (ADR §11.6).
func Exists(dir string) (bool, error) {
	_, err := os.Lstat(filepath.Join(dir, config.CacheFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, errClass("stat", ErrCacheUnavailable)
	}
	return true, nil
}

// WipeDir deletes the cache directory and everything in it: cache.db,
// compaction temp files, lock files (R-CA-7). A symlink in place of the
// directory is removed itself, never followed. The caller shreds the key first.
func WipeDir(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errClass("wipe", ErrCacheUnavailable)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		err = os.Remove(dir)
	} else {
		err = os.RemoveAll(dir)
	}
	if err != nil {
		return errClass("wipe", ErrCacheUnavailable)
	}
	return nil
}

// prepareDir creates dir (0700) or checks it: a real directory, owned by the
// user, with no group/other bits (fixed when possible). Never a symlink: the
// checks and the chmod run on a handle opened with O_NOFOLLOW, not by path.
func prepareDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), dirMode); err != nil {
		return errClass("prepare dir", ErrCacheUnavailable)
	}
	if err := os.Mkdir(dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return errClass("prepare dir", ErrCacheUnavailable)
	}
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return errClass("prepare dir", ErrCacheUnavailable)
	}
	defer f.Close()
	return checkHandle(f, true, dirMode)
}

// checkFile accepts a missing file, or a regular file owned by the user
// (mode fixed to 0600). A truncated file is ErrCorrupt.
func checkFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errClass("check file", ErrCacheUnavailable)
	}
	defer f.Close()
	if err := checkHandle(f, false, fileMode); err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return errClass("check file", ErrCacheUnavailable)
	}
	if size := info.Size(); size > 0 && size < int64(minPagesInFile*os.Getpagesize()) {
		return errClass("check file", ErrCorrupt)
	}
	return nil
}

// checkHandle verifies type and owner on the open handle, and removes
// group/other bits with fchmod, so nothing can be swapped in between.
func checkHandle(f *os.File, wantDir bool, want fs.FileMode) error {
	info, err := f.Stat()
	if err != nil || !ownedByUser(info) {
		return errClass("check mode", ErrCacheUnavailable)
	}
	if (wantDir && !info.IsDir()) || (!wantDir && !info.Mode().IsRegular()) {
		return errClass("check mode", ErrCacheUnavailable)
	}
	if info.Mode().Perm()&groupOtherBits == 0 {
		return nil
	}
	if err := f.Chmod(want); err != nil {
		return errClass("fix mode", ErrCacheUnavailable)
	}
	return nil
}

func ownedByUser(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// removeLeftovers deletes compaction temp files left by a crash (R-CA-7).
func removeLeftovers(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errClass("clean dir", ErrCacheUnavailable)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), compactPrefix) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return errClass("clean dir", ErrCacheUnavailable)
			}
		}
	}
	return nil
}

// openNoFollow is bbolt's file opener: never through a symlink (R-CA-4).
func openNoFollow(name string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag|syscall.O_NOFOLLOW, perm)
}

// openNewNoFollow also refuses an existing file (compaction target).
func openNewNoFollow(name string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag|syscall.O_NOFOLLOW|os.O_EXCL, perm)
}

// syncDir makes a rename durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
