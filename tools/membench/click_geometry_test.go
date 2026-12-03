package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppendPrivateClickTraceRequiresPrivateRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run1-click-debug.txt")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	appendPrivateClickTrace(path, "ui_bounds_status=ready\n")
	if got, err := os.ReadFile(path); err != nil || string(got) != "ui_bounds_status=ready\n" {
		t.Fatalf("private trace was not written: %q %v", got, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	appendPrivateClickTrace(path, "ui_bounds_status=unsafe\n")
	if got, err := os.ReadFile(path); err != nil || string(got) != "ui_bounds_status=ready\n" {
		t.Fatalf("non-private trace was changed: %q %v", got, err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	appendPrivateClickTrace(link, "ui_bounds_status=unsafe\n")
	if got, err := os.ReadFile(path); err != nil || string(got) != "ui_bounds_status=ready\n" {
		t.Fatalf("symlink target was changed: %q %v", got, err)
	}
}
