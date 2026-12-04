package ui

import (
	"fmt"
	"testing"

	"fyne.io/fyne/v2"

	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

func TestBenchmarkListReadyRequiresPaintedSyntheticFirstRow(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	list := h.shell.main.list
	list.benchmarkRows = make(map[fyne.CanvasObject]int)
	list.items = make([]domain.Conversation, config.CacheMaxConversations)
	for i := range list.items {
		list.items[i].ID = fmt.Sprintf("bench-conv-%03d", i)
	}
	if list.benchmarkListReady(h.window) {
		t.Fatal("200 model items passed before a synthetic row was bound and painted")
	}
	list.list.Refresh()
	h.window.Content().Refresh()
	if image := h.window.Canvas().Capture(); image == nil {
		t.Fatal("no completed canvas frame")
	}
	if !list.benchmarkListReady(h.window) {
		t.Fatal("completed frame with visible synthetic first row was not accepted")
	}
}

func TestBenchmarkViewportReportsOnlyRenderedIntersectingMessages(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, HistoryPerConv: 50})
	h.waitReady()
	tv := h.shell.main.thread
	tv.benchmarkRows = make(map[fyne.CanvasObject]int)
	h.openFirst()
	h.queue.drain()
	h.window.Content().Refresh()
	if image := h.window.Canvas().Capture(); image == nil {
		t.Fatal("no completed canvas frame")
	}
	frame := tv.benchmarkViewport(h.window)
	if frame.ConversationID != tv.convID() || len(frame.VisibleMessageIDs) == 0 ||
		len(frame.VisibleMessageIDs) >= len(tv.items) {
		t.Fatalf("viewport frame has %d of %d items for %q", len(frame.VisibleMessageIDs), len(tv.items), frame.ConversationID)
	}
	if frame.WindowOldestID == "" || frame.WindowNewestID == "" {
		t.Fatal("frame lacks the current 200-message window endpoints")
	}
	if frame.WindowMessageCount <= 0 || frame.WindowMessageCount < len(frame.VisibleMessageIDs) {
		t.Fatalf("invalid message count for viewport: %d visible, %d in window", len(frame.VisibleMessageIDs), frame.WindowMessageCount)
	}
	if len(frame.WindowMessageIDs) != frame.WindowMessageCount {
		t.Fatalf("reported %d window messages but captured %d IDs", frame.WindowMessageCount, len(frame.WindowMessageIDs))
	}
	for _, id := range frame.VisibleMessageIDs {
		if id == "" {
			t.Fatal("viewport counted an empty or loading row")
		}
	}
}
