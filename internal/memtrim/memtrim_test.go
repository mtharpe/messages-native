package memtrim

import (
	"runtime"
	"runtime/debug"
	"testing"

	"messages-native/internal/config"
)

func TestApplySetsLimits(t *testing.T) {
	Apply()
	if got := debug.SetGCPercent(config.GCPercent); got != config.GCPercent {
		t.Fatalf("GC percent %d, want %d", got, config.GCPercent)
	}
	if got := debug.SetMemoryLimit(-1); got != config.MemoryLimitBytes {
		t.Fatalf("memory limit %d, want %d", got, config.MemoryLimitBytes)
	}
}

// Release hands freed heap back: after dropping a large allocation, the
// released bytes cover it.
func TestReleaseReturnsFreedHeap(t *testing.T) {
	const size = 32 << 20
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = 1
	}
	buf = nil
	runtime.KeepAlive(buf)
	Release()
	var st runtime.MemStats
	runtime.ReadMemStats(&st)
	if st.HeapReleased < size {
		t.Fatalf("released %d MB, want at least %d MB", st.HeapReleased>>20, size>>20)
	}
}
