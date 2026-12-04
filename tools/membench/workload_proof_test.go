package main

import (
	"fmt"
	"testing"

	"messages-native/internal/config"
)

func proofFrame(conv int, first, count, windowOldest, windowNewest int) benchmarkFrame {
	id := fmt.Sprintf("bench-conv-%03d", conv)
	visible := make([]string, 0, count)
	for ordinal := first; ordinal < first+count; ordinal++ {
		visible = append(visible, fmt.Sprintf("%s-m%05d", id, ordinal))
	}
	window := make([]string, 0, windowOldest-windowNewest+1)
	for ordinal := windowOldest; ordinal >= windowNewest; ordinal-- {
		window = append(window, fmt.Sprintf("%s-m%05d", id, ordinal))
	}
	return benchmarkFrame{ConversationID: id, VisibleMessageIDs: visible,
		WindowOldestID:     fmt.Sprintf("%s-m%05d", id, windowOldest),
		WindowNewestID:     fmt.Sprintf("%s-m%05d", id, windowNewest),
		WindowMessageCount: windowOldest - windowNewest + 1,
		WindowMessageIDs:   window, Completed: true}
}

func olderPageWindow(first, count int) (oldest, newest int) {
	oldest = ((first+count-1)/config.PageSize+1)*config.PageSize - 1
	newest = max(0, oldest-config.WindowMaxMessages+1)
	return oldest, newest
}

// The positive traversal ends its older phase in window [850,1049]. On the
// return, each 50-message load shifts both bounds toward newer history.
func newerPageWindow(first int) (oldest, newest int) {
	_, newest = olderPageWindow(1000, 10)
	for first < newest {
		newest -= config.PageSize
	}
	return newest + config.WindowMaxMessages - 1, newest
}

func openedProof(t *testing.T) *workloadProof {
	t.Helper()
	p, err := newWorkloadProof(seedManifest{Conversations: 200, MessagesPerConversation: 2000})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := p.ExpectOpen(i); err != nil {
			t.Fatal(err)
		}
		if err := p.Observe(proofFrame(i, 0, 1, 49, 0)); err != nil {
			t.Fatal(err)
		}
	}
	if p.OpenCount() != 10 {
		t.Fatalf("confirmed %d opens, want 10", p.OpenCount())
	}
	return p
}

func TestWorkloadProofAcceptsVisibleBidirectionalTraversal(t *testing.T) {
	p := openedProof(t)
	if err := p.BeginOlder(); err != nil {
		t.Fatal(err)
	}
	for ordinal := 0; ordinal < 1010; ordinal += 10 {
		oldest, newest := olderPageWindow(ordinal, 10)
		if err := p.Observe(proofFrame(9, ordinal, 10, oldest, newest)); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.BeginNewer(); err != nil {
		t.Fatal(err)
	}
	for ordinal := 1000; ordinal >= 0; ordinal -= 10 {
		oldest, newest := newerPageWindow(ordinal)
		if err := p.Observe(proofFrame(9, ordinal, 10, oldest, newest)); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Finish(); err != nil {
		t.Fatal(err)
	}
	if p.OlderCount() < 1000 || p.NewerCount() < 1000 || !p.OlderPaged() || !p.NewerPaged() {
		t.Fatalf("incomplete proof: older=%d newer=%d paged=%v/%v", p.OlderCount(), p.NewerCount(), p.OlderPaged(), p.NewerPaged())
	}
}

func TestWorkloadProofRejectsWrongSeedAndOpenOrder(t *testing.T) {
	if _, err := newWorkloadProof(seedManifest{Conversations: 3, MessagesPerConversation: 2}); err == nil {
		t.Fatal("accepted a partial seed")
	}
	p, err := newWorkloadProof(seedManifest{Conversations: 200, MessagesPerConversation: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ExpectOpen(1); err == nil {
		t.Fatal("accepted a skipped first thread")
	}
	if err := p.ExpectOpen(0); err != nil {
		t.Fatal(err)
	}
	if err := p.Observe(proofFrame(1, 0, 1, 49, 0)); err == nil {
		t.Fatal("accepted the wrong opened thread")
	}
}

func TestWorkloadProofRequiresVisibleCompletedFrame(t *testing.T) {
	p, _ := newWorkloadProof(seedManifest{Conversations: 200, MessagesPerConversation: 2000})
	_ = p.ExpectOpen(0)
	frame := proofFrame(0, 0, 1, 49, 0)
	frame.Completed = false
	_ = p.Observe(frame)
	if p.OpenCount() != 0 {
		t.Fatal("counted a frame before paint completed")
	}
	frame.Completed = true
	frame.VisibleMessageIDs = nil
	if err := p.Observe(frame); err != nil {
		t.Fatalf("transient empty frame must wait: %v", err)
	}
	if p.OpenCount() != 0 {
		t.Fatal("counted a pooled/offscreen or placeholder row")
	}
}

func TestWorkloadProofWaitsForBlankPagingFrame(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	frame := benchmarkFrame{ConversationID: syntheticConversationID(9), Completed: true}
	if err := p.Observe(frame); err != nil {
		t.Fatalf("paging placeholder must wait for a visible message: %v", err)
	}
	if p.OlderCount() != 0 {
		t.Fatal("counted a loading placeholder")
	}
}

func TestWorkloadProofRejectsEndpointJumpAndMissingPage(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	for _, ordinal := range []int{0, 1000} {
		_ = p.Observe(proofFrame(9, ordinal, 1, 49, 0))
	}
	if err := p.BeginNewer(); err == nil {
		t.Fatal("endpoint-only jump or missing page shift passed older proof")
	}
}

func TestWorkloadProofRejectsVisibleMessageOutsideWindow(t *testing.T) {
	p := openedProof(t)
	if err := p.BeginOlder(); err != nil {
		t.Fatal(err)
	}
	if err := p.Observe(proofFrame(9, 1000, 1, 49, 0)); err == nil {
		t.Fatal("accepted visible message 1000 outside reported window 0..49")
	}
}

func TestWorkloadProofRejectsSkippedWindowAndOversizedSpan(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	if err := p.Observe(proofFrame(9, 1000, 1, 1049, 1000)); err == nil {
		t.Fatal("accepted endpoint-only jump over unobserved page windows")
	}
	p = openedProof(t)
	_ = p.BeginOlder()
	if err := p.Observe(proofFrame(9, 1, 1, 300, 0)); err == nil {
		t.Fatal("accepted window span above the 200-message RAM cap")
	}
}

func TestWorkloadProofAcceptsFiftyMessagePageWindow(t *testing.T) {
	p := openedProof(t) // the opened synthetic thread starts with one 50-message page
	if err := p.BeginOlder(); err != nil {
		t.Fatal(err)
	}
	if err := p.Observe(proofFrame(9, 10, 5, 49, 0)); err != nil {
		t.Fatalf("valid 50-message window rejected: %v", err)
	}
}

func TestWorkloadProofRejectsEndpointOnlyWindowExpansion(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	frame := proofFrame(9, 50, 1, 99, 0)
	frame.WindowMessageCount = 50 // endpoint claims 100 messages, only 50 were loaded
	if err := p.Observe(frame); err == nil {
		t.Fatal("accepted endpoint expansion without a matching loaded window")
	}
}

func TestWorkloadProofRejectsDuplicateAndGapInsideWindow(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	frame := proofFrame(9, 0, 1, 49, 0)
	frame.WindowMessageIDs[48] = "bench-conv-009-m00002" // duplicate 2, missing 1
	if err := p.Observe(frame); err == nil {
		t.Fatal("accepted duplicate ordinal 2 with missing ordinal 1")
	}
}

func TestWorkloadProofRejectsTenOrdinalWindowDriftAsPaging(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	for ordinal := 0; ordinal < 1010; ordinal += 10 {
		if err := p.Observe(proofFrame(9, ordinal, 10, ordinal+49, ordinal)); err != nil {
			t.Fatalf("coherent drift frame rejected before paging decision: %v", err)
		}
	}
	if err := p.BeginNewer(); err == nil {
		t.Fatal("10-ordinal window drift was mistaken for 50-message page receipts")
	}
}

func TestWorkloadProofRejectsTenOrdinalNewerDriftAsPaging(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	for ordinal := 0; ordinal < 1010; ordinal += 10 {
		oldest := ((ordinal+9)/config.PageSize+1)*config.PageSize - 1
		newest := max(0, oldest-2*config.PageSize+1)
		if err := p.Observe(proofFrame(9, ordinal, 10, oldest, newest)); err != nil {
			t.Fatalf("older page frame rejected: %v", err)
		}
	}
	if err := p.BeginNewer(); err != nil {
		t.Fatalf("valid older page sequence rejected: %v", err)
	}
	for ordinal := 1000; ordinal >= 0; ordinal -= 10 {
		newest := max(0, ordinal-config.PageSize)
		oldest := newest + 2*config.PageSize - 1
		if err := p.Observe(proofFrame(9, ordinal, 10, oldest, newest)); err != nil {
			t.Fatalf("coherent newer drift frame rejected before paging decision: %v", err)
		}
	}
	if err := p.Finish(); err == nil {
		t.Fatal("10-ordinal newer drift was mistaken for 50-message page receipts")
	}
}

func TestWorkloadProofAcceptsTwoHundredMessageWindow(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	if err := p.Observe(proofFrame(9, 150, 5, 199, 0)); err != nil {
		t.Fatalf("coherent 200-message window rejected: %v", err)
	}
}

func TestWorkloadProofRejects999AndOneWayTraversal(t *testing.T) {
	p := openedProof(t)
	_ = p.BeginOlder()
	for ordinal := 0; ordinal < 999; ordinal++ {
		_ = p.Observe(proofFrame(9, ordinal, 1, ordinal+49, ordinal))
	}
	if err := p.BeginNewer(); err == nil {
		t.Fatal("999 visible older ordinals passed")
	}
	p = openedProof(t)
	_ = p.BeginOlder()
	for ordinal := 0; ordinal < 1001; ordinal++ {
		_ = p.Observe(proofFrame(9, ordinal, 1, ordinal+49, ordinal))
	}
	if err := p.Finish(); err == nil {
		t.Fatal("older-only traversal passed")
	}
}
