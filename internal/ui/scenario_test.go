package ui

import (
	"testing"
	"time"

	"messages-native/internal/ui/preview"
)

// scenarioTick paces the scenario in tests; each tick also runs queued UI work.
const scenarioTick = 5 * time.Millisecond

func TestScenarioOpensAndScrollsThreads(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, HistoryPerConv: testHistory})
	h.waitReady()
	tick := time.NewTicker(scenarioTick)
	defer tick.Stop()
	opened := map[string]bool{}
	do := func(f func()) {
		h.queue.drain()
		f()
		if id := h.shell.main.thread.convID(); id != "" {
			opened[id] = true
		}
	}
	pause := func(time.Duration) { <-tick.C; h.queue.drain() }
	sc := Scenario{Threads: 3, ScrollsPerThread: 2, Step: scenarioTick}
	if !runScenario(h.shell, sc, do, pause) {
		t.Fatal("scenario gave up")
	}
	if len(opened) != 3 {
		t.Fatalf("opened %d distinct threads, want 3", len(opened))
	}
	h.queue.drain()
	if n := messageCount(h.shell.main.thread); n <= testPage {
		t.Fatalf("scrolling up did not page older messages in (%d in the window)", n)
	}
}
