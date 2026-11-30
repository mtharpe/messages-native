package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"testing"

	"messages-native/internal/ui/preview"
)

// memProbeEnv enables TestMemoryProbe: it writes a heap profile there.
// MN_MEMPROBE=/tmp/dir go test -run MemoryProbe ./internal/ui
const memProbeEnv = "MN_MEMPROBE"

// Probe scenario, close to QA's #16 load: open threads, scroll each.
const (
	probeThreads      = 10
	probeHistory      = 400
	probeScrollRounds = 4
)

func heapMB() float64 {
	runtime.GC()
	debug.FreeOSMemory()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.HeapInuse) / (1 << 20)
}

// TestMemoryProbe reports the Go heap the UI holds (headless: no GL) before
// and after opening threads and scrolling, then after closing the thread.
func TestMemoryProbe(t *testing.T) {
	dir := os.Getenv(memProbeEnv)
	if dir == "" {
		t.Skip(memProbeEnv + " not set")
	}
	runtime.MemProfileRate = 1 // record every allocation from here on
	h := newHarness(t, preview.Options{Paired: true, HistoryPerConv: probeHistory})
	h.waitReady()
	base := heapMB()
	writeHeap(t, dir, "base.pprof")
	m := h.shell.main
	for i := range probeThreads {
		m.list.list.Select(i % len(m.list.items)) // the seeded conversations, in turn
		tv := m.thread
		h.waitFor("thread", func() bool { return firstMessageIndex(tv.items) >= 0 })
		for range probeScrollRounds {
			tv.list.ScrollToTop()
			h.queue.drain()
		}
	}
	loaded := heapMB()
	m.thread.close()
	h.queue.drain()
	closed := heapMB()
	t.Logf("heap in use: start %.1f MB, after %d threads scrolled %.1f MB, thread closed %.1f MB",
		base, probeThreads, loaded, closed)
	writeHeap(t, dir, "heap.pprof")
}

func writeHeap(t *testing.T, dir, name string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := pprof.WriteHeapProfile(f); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stderr, "heap profile:", f.Name())
}
