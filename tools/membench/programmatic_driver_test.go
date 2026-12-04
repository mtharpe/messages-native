package main

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"messages-native/internal/ui"
)

type syntheticProgramActions struct {
	mu             sync.Mutex
	opens          []int
	current        int
	ordinal        int
	newer          bool
	skipFirstOlder bool
	olderCalls     int
	rejectOpen     int
}

func (a *syntheticProgramActions) Open(index int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if index != len(a.opens) {
		return false
	}
	if index == a.rejectOpen {
		return false
	}
	a.opens = append(a.opens, index)
	a.current, a.ordinal, a.newer = index, 0, false
	return true
}

func (a *syntheticProgramActions) PrepareOpen(index int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.current == index
}

func (a *syntheticProgramActions) Scroll(older bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != 9 {
		return false
	}
	a.newer = !older
	if older {
		a.olderCalls++
		if a.skipFirstOlder && a.olderCalls == 1 {
			return true // one bounded step within already visible rows
		}
		a.ordinal = min(1000, a.ordinal+10)
	} else {
		a.ordinal = max(0, a.ordinal-10)
	}
	return true
}

func (a *syntheticProgramActions) AlignToOrdinal(ordinal int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != 9 || ordinal < 0 || ordinal > 1999 {
		return false
	}
	a.ordinal = ordinal
	return true
}

func (a *syntheticProgramActions) frame() ui.BenchmarkViewportFrame {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current < 0 {
		return ui.BenchmarkViewportFrame{ListReady: true}
	}
	first, count := a.ordinal, 10
	if a.current < 9 {
		first, count = 0, 1
	}
	oldest, newest := olderPageWindow(first, count)
	if a.newer {
		oldest, newest = newerPageWindow(first)
	}
	frame := proofFrame(a.current, first, count, oldest, newest)
	return ui.BenchmarkViewportFrame{ConversationID: frame.ConversationID,
		VisibleMessageIDs: frame.VisibleMessageIDs, WindowOldestID: frame.WindowOldestID,
		WindowNewestID: frame.WindowNewestID, WindowMessageCount: frame.WindowMessageCount,
		WindowMessageIDs: frame.WindowMessageIDs, ListReady: true}
}

func TestProgrammaticDriverProvesTenOpensAndBidirectionalTraversal(t *testing.T) {
	proofPath, controlPath := privateProofFiles(t)
	r, err := newWorkloadRuntimeForMethod(seedManifest{Conversations: 200, MessagesPerConversation: 2000},
		proofPath, controlPath, programmaticMethodVersion)
	if err != nil {
		t.Fatal(err)
	}
	actions := &syntheticProgramActions{current: -1, skipFirstOlder: true, rejectOpen: -1}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if r.NeedsFrame() {
					r.Observe(actions.frame())
				}
			}
		}
	}()
	defer close(stop)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(proofPath)
		if strings.Contains(string(data), "list_frame=1") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	writeProofControl(t, controlPath, "start")
	if err := runProgrammaticViewport(proofPath, controlPath, actions); err != nil {
		t.Fatal(err)
	}
	proof, err := os.ReadFile(proofPath)
	if err != nil || !strings.Contains(string(proof), "proof_status=passed") ||
		!strings.Contains(string(proof), "older_ready=1") || !strings.Contains(string(proof), "newer_ready=1") {
		t.Fatalf("incomplete programmatic proof: %q %v", proof, err)
	}
	if len(actions.opens) != 10 {
		t.Fatalf("opened %d conversations, want 10", len(actions.opens))
	}
}

func TestProgrammaticDriverRejectsUnconfirmedSelection(t *testing.T) {
	proofPath, controlPath := privateProofFiles(t)
	r, err := newWorkloadRuntimeForMethod(seedManifest{Conversations: 200, MessagesPerConversation: 2000},
		proofPath, controlPath, programmaticMethodVersion)
	if err != nil {
		t.Fatal(err)
	}
	r.Observe(ui.BenchmarkViewportFrame{ListReady: true})
	writeProofControl(t, controlPath, "start")
	if err := runProgrammaticViewport(proofPath, controlPath,
		&syntheticProgramActions{current: -1, rejectOpen: 0}); err == nil {
		t.Fatal("accepted a rejected first synthetic selection")
	}
	data, err := os.ReadFile(proofPath)
	if err != nil || strings.Contains(string(data), "proof_status=passed") {
		t.Fatalf("rejected selection produced an acceptance proof: %q %v", data, err)
	}
}
