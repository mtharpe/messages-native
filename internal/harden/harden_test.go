package harden

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestApplyDisablesCoreDumps(t *testing.T) {
	if err := Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	var lim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &lim); err != nil {
		t.Fatal(err)
	}
	if lim.Cur != 0 {
		t.Fatalf("RLIMIT_CORE = %d, want 0", lim.Cur)
	}
}

func TestSecondInstanceIsRefused(t *testing.T) {
	dir := t.TempDir()
	first, err := lockAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockAt(dir); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second lock: got %v, want ErrAlreadyRunning", err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	again, err := lockAt(dir)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	defer again.Release()
	entries, _ := os.ReadDir(dir)
	info, err := os.Stat(filepath.Join(dir, entries[0].Name()))
	if err != nil || info.Mode().Perm() != lockFileMode || info.Size() != 0 {
		t.Fatalf("lock file mode %v size %d, want 0600 and empty", info.Mode().Perm(), info.Size())
	}
}

func TestLockRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, lockName())
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
	if _, err := lockAt(dir); err == nil {
		t.Fatal("lock followed a symlink")
	}
}

// A lock location that fails is skipped for the next one.
func TestLockFallsBackPastUnusableDirs(t *testing.T) {
	good := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("TMPDIR", good)
	lock, err := LockInstance()
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer lock.Release()
	if _, err := os.Stat(filepath.Join(good, lockName())); err != nil {
		t.Fatal("lock not taken in the fallback directory")
	}
}

// A lock file that is not ours (here: a directory in its place, as a
// planted object would be) is refused, never treated as "already running".
func TestLockRefusesForeignObject(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, lockName()), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := lockAt(dir); err == nil || errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("got %v, want a refusal that is not ErrAlreadyRunning", err)
	}
}
