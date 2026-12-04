package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSeedManifestRecordsCompletedDimensions(t *testing.T) {
	dir := privateSeedDir(t)
	if err := seed(dir, 3, 2, false); err != nil {
		t.Fatal(err)
	}
	manifest, err := readSeedManifest(dir)
	if err != nil || manifest.Conversations != 3 || manifest.MessagesPerConversation != 2 {
		t.Fatalf("manifest = %+v, err %v", manifest, err)
	}
}

func privateSeedDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSeedRejectsNonemptyDirectory(t *testing.T) {
	dir := privateSeedDir(t)
	if err := os.WriteFile(filepath.Join(dir, markerName), []byte(markerHeader+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seed(dir, 200, 2000, false); err == nil {
		t.Fatal("seed accepted a stale marker and nonempty directory")
	}
}

func TestSeedManifestRejectsIncompleteOrMalformedMarker(t *testing.T) {
	for _, body := range []string{
		"membench synthetic cache\n",
		"membench synthetic cache\nconversations=200\n",
		"membench synthetic cache\nconversations=200\nmessages_per_conversation=0\n",
		"membench synthetic cache\nconversations=200\nmessages_per_conversation=2000\nextra=1\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, markerName), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSeedManifest(dir); err == nil {
			t.Fatalf("accepted invalid marker %q", body)
		}
	}
}
