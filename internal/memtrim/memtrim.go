package memtrim

import (
	"runtime/debug"

	"messages-native/internal/config"
)

// Apply sets the Go runtime limits: a soft memory limit, and a GC percent
// below the default so the heap grows to about 1.5x the live data instead of
// 2x. main calls it first; benchmarks call it to measure the real app.
func Apply() {
	debug.SetMemoryLimit(config.MemoryLimitBytes)
	debug.SetGCPercent(config.GCPercent)
}

// Release runs a GC, returns all freed Go memory to the OS, and asks the C
// allocator to give back its free pages (glibc only; a no-op elsewhere).
// It costs one GC cycle: call it when idle, not on a hot path.
func Release() {
	debug.FreeOSMemory()
	releaseC()
}
