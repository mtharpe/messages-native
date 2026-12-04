package ui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"

	"messages-native/internal/config"
)

// BenchmarkProgrammaticActions touches the real Fyne list widgets. Only the
// synthetic membench binary installs this option; release startup never does.
type BenchmarkProgrammaticActions struct {
	shell *shell
	do    func(func())
}

const (
	benchmarkViewportStepFraction = 4
	benchmarkOpenCount            = 10
	benchmarkNewestOrdinalMax     = 10
)

// Open selects one exact synthetic conversation through the real list callback.
func (a *BenchmarkProgrammaticActions) Open(index int) bool {
	ok := false
	a.do(func() {
		if a.shell.main == nil || index < 0 || index >= benchmarkOpenCount {
			return
		}
		list := a.shell.main.list
		if list.offset() != 0 || len(list.items) != config.CacheMaxConversations ||
			list.items[index].ID != fmt.Sprintf("bench-conv-%03d", index) {
			return
		}
		list.list.Select(index)
		ok = true
	})
	return ok
}

// PrepareOpen waits for a loaded, rendered thread and places the viewport at
// its newest end before the proof command is issued. It does not score an open.
func (a *BenchmarkProgrammaticActions) PrepareOpen(index int) bool {
	ready := false
	a.do(func() {
		if a.shell.main == nil || index < 0 || index >= benchmarkOpenCount ||
			a.shell.confirmer.window == nil {
			return
		}
		thread := a.shell.main.thread
		if thread.convID() != fmt.Sprintf("bench-conv-%03d", index) || firstMessageIndex(thread.items) < 0 {
			return
		}
		thread.scrollToBottom()
		thread.list.Refresh()
		if a.shell.confirmer.window.Canvas().Capture() == nil {
			return
		}
		frame := thread.benchmarkViewport(a.shell.confirmer.window)
		if len(frame.VisibleMessageIDs) == 0 {
			return
		}
		if index == benchmarkOpenCount-1 {
			prefix := fmt.Sprintf("bench-conv-%03d-m", index)
			for _, id := range frame.VisibleMessageIDs {
				raw := strings.TrimPrefix(id, prefix)
				ordinal, err := strconv.Atoi(raw)
				if err == nil && strings.HasPrefix(id, prefix) && len(raw) == 5 &&
					ordinal >= 0 && ordinal <= benchmarkNewestOrdinalMax && fmt.Sprintf("%05d", ordinal) == raw {
					ready = true
					return
				}
			}
			return
		}
		ready = true
	})
	return ready
}

// Scroll moves at most one quarter of the thread viewport per call. The proof
// observer, not this call count, determines whether a message was traversed.
func (a *BenchmarkProgrammaticActions) Scroll(older bool) bool {
	ok := false
	a.do(func() {
		if a.shell.main == nil || a.shell.main.thread.convID() != "bench-conv-009" {
			return
		}
		thread := a.shell.main.thread
		list := thread.list
		step := list.Size().Height / benchmarkViewportStepFraction
		if step <= 0 {
			return
		}
		offset := list.GetScrollOffset()
		if older {
			if !thread.olderRequested {
				thread.benchmarkAllowOlder = true
			}
			list.ScrollToOffset(max(0, offset-step))
		} else {
			if !thread.newerRequested {
				thread.benchmarkAllowNewer = true
			}
			list.ScrollToOffset(offset + step)
		}
		thread.pageIfEndVisible() // recheck a loading row already at a clamped edge
		ok = true
	})
	return ok
}

// AlignToOrdinal restores an already rendered synthetic message after a
// newer page replaces the oldest RAM slice. It lets the benchmark scan every
// newly loaded message instead of accepting an offset-induced visual jump.
func (a *BenchmarkProgrammaticActions) AlignToOrdinal(ordinal int) bool {
	if ordinal < 0 || ordinal >= config.CacheMaxMessagesPerConversation {
		return false
	}
	found := false
	a.do(func() {
		if a.shell.main == nil || a.shell.main.thread.convID() != "bench-conv-009" {
			return
		}
		thread := a.shell.main.thread
		want := fmt.Sprintf("bench-conv-009-m%05d", ordinal)
		for index, item := range thread.items {
			if item.kind == itemMessage && item.msg.ID == want {
				thread.list.ScrollToOffset(offsetOf(thread.heights, index))
				thread.list.Refresh()
				found = true
				return
			}
		}
	})
	return found
}

// WithBenchmarkProgrammaticActions runs a benchmark-only driver after the
// window is attached. The driver waits for the shell's post-paint start gate.
func WithBenchmarkProgrammaticActions(run func(*BenchmarkProgrammaticActions)) Option {
	return func(options *runOptions) {
		previous := options.afterShow
		options.afterShow = func(shell *shell) {
			if previous != nil {
				previous(shell)
			}
			if shell.main != nil {
				shell.main.thread.benchmarkPageGate = true
			}
			go run(&BenchmarkProgrammaticActions{shell: shell, do: fyne.DoAndWait})
		}
	}
}
