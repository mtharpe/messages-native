package ui

import (
	"time"

	"fyne.io/fyne/v2"

	"messages-native/internal/config"
)

const benchmarkFirstConversationID = "bench-conv-000"

// benchmarkFrameInterval bounds how often the synthetic observer captures a
// completed frame. It stops before the idle PSS sample.
const benchmarkFrameInterval = 100 * time.Millisecond

// BenchmarkViewportFrame is the synthetic benchmark's completed-frame input.
// The UI passes IDs only in memory to the opt-in membench observer; it never
// writes conversation content or enables this path in the release app.
type BenchmarkViewportFrame struct {
	ConversationID     string
	VisibleMessageIDs  []string
	WindowOldestID     string
	WindowNewestID     string
	WindowMessageCount int
	WindowMessageIDs   []string
	ListReady          bool
	BoundRows          int
	CanvasRows         int
	ViewportHeight     int
}

// benchmarkViewport reports only rendered message holders intersecting the
// thread's actual viewport. Call it after a successful canvas Capture.
func (t *threadView) benchmarkViewport(window fyne.Window) BenchmarkViewportFrame {
	frame := BenchmarkViewportFrame{ConversationID: t.conv.ID,
		BoundRows: len(t.benchmarkRows), ViewportHeight: int(t.list.Size().Height)}
	if t.benchmarkRows == nil || t.conv.ID == "" || t.list.Size().Height <= 0 {
		return frame
	}
	for _, item := range t.items {
		if item.kind == itemMessage {
			frame.WindowMessageCount++
			frame.WindowMessageIDs = append(frame.WindowMessageIDs, item.msg.ID)
			if frame.WindowOldestID == "" {
				frame.WindowOldestID = item.msg.ID
			}
		}
	}
	for i := len(t.items) - 1; i >= 0; i-- {
		if t.items[i].kind == itemMessage {
			frame.WindowNewestID = t.items[i].msg.ID
			break
		}
	}
	driver := fyne.CurrentApp().Driver()
	viewport := driver.AbsolutePositionForObject(t.list)
	viewSize := t.list.Size()
	for object, id := range t.benchmarkRows {
		if driver.CanvasForObject(object) == window.Canvas() {
			frame.CanvasRows++
		}
		if id < 0 || id >= len(t.items) || t.items[id].kind != itemMessage || !object.Visible() ||
			driver.CanvasForObject(object) != window.Canvas() {
			continue
		}
		pos, size := driver.AbsolutePositionForObject(object), object.Size()
		if pos.X < viewport.X+viewSize.Width && pos.X+size.Width > viewport.X &&
			pos.Y < viewport.Y+viewSize.Height && pos.Y+size.Height > viewport.Y {
			frame.VisibleMessageIDs = append(frame.VisibleMessageIDs, t.items[id].msg.ID)
		}
	}
	return frame
}

// benchmarkListReady requires a bound first synthetic row in the list's
// viewport after the same completed canvas capture as the thread observer.
// The 200-item model alone does not establish that the list has painted.
func (l *conversationList) benchmarkListReady(window fyne.Window) bool {
	if l.benchmarkRows == nil || len(l.items) != config.CacheMaxConversations ||
		l.items[0].ID != benchmarkFirstConversationID || l.offset() != 0 ||
		!l.list.Visible() || l.list.Size().Height <= 0 {
		return false
	}
	driver := fyne.CurrentApp().Driver()
	viewport := driver.AbsolutePositionForObject(l.list)
	viewSize := l.list.Size()
	for object, id := range l.benchmarkRows {
		if id != 0 || !object.Visible() || driver.CanvasForObject(object) != window.Canvas() {
			continue
		}
		row, ok := holderRow[*convTemplate](object)
		if !ok || !row.row.root.Visible() || row.row.conv.ID != benchmarkFirstConversationID {
			continue
		}
		pos, size := driver.AbsolutePositionForObject(object), object.Size()
		if pos.X < viewport.X+viewSize.Width && pos.X+size.Width > viewport.X &&
			pos.Y < viewport.Y+viewSize.Height && pos.Y+size.Height > viewport.Y {
			return true
		}
	}
	return false
}

// WithBenchmarkViewportObserver is installed only by tools/membench. The
// release app never references it, so no observer or frame capture runs there.
// Returning false stops observation before the benchmark's idle period.
func WithBenchmarkViewportObserver(needsFrame func() bool, observe func(BenchmarkViewportFrame) bool) Option {
	return func(options *runOptions) {
		previous := options.afterShow
		options.afterShow = func(shell *shell) {
			if previous != nil {
				previous(shell)
			}
			if shell.main == nil || shell.confirmer.window == nil {
				return
			}
			shell.main.thread.benchmarkRows = make(map[fyne.CanvasObject]int)
			shell.main.list.benchmarkRows = make(map[fyne.CanvasObject]int)
			shell.main.list.list.Refresh()
			go sampleBenchmarkFrames(shell, shell.confirmer.window, needsFrame, observe)
		}
	}
}

func sampleBenchmarkFrames(shell *shell, window fyne.Window, needsFrame func() bool, observe func(BenchmarkViewportFrame) bool) {
	ticker := time.NewTicker(benchmarkFrameInterval)
	defer ticker.Stop()
	refreshed := false
	for range ticker.C {
		if !needsFrame() {
			continue
		}
		var frame BenchmarkViewportFrame
		var completed bool
		fyne.DoAndWait(func() {
			if !refreshed {
				shell.root.Refresh()
				refreshed = true
			}
			if shell.main != nil && shell.main.thread.convID() != "" &&
				len(shell.main.thread.items) > 0 && len(shell.main.thread.benchmarkRows) == 0 {
				shell.main.thread.list.Refresh() // bind the new thread before capture
			}
			if shell.main == nil || window.Canvas().Capture() == nil {
				return
			}
			frame = shell.main.thread.benchmarkViewport(window)
			frame.ListReady = shell.main.list.benchmarkListReady(window)
			completed = true
		})
		if completed && !observe(frame) {
			return
		}
	}
}
