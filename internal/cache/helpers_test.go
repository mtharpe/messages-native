package cache

import (
	"crypto/rand"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, masterLen)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

// openTestStore opens a bolt store and closes it at the end of the test.
func openTestStore(t *testing.T, dir string, key []byte) Store {
	t.Helper()
	s, err := Open(dir, key)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
