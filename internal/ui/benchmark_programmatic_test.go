package ui

import (
	"fmt"
	"testing"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

type benchmarkPagingSpy struct {
	view.Backend
	older int
	newer int
}

func (s *benchmarkPagingSpy) LoadOlder(string) { s.older++ }
func (s *benchmarkPagingSpy) LoadNewer(string) { s.newer++ }

func TestBenchmarkPageGateAllowsOneRealRequestPerStep(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	thread := h.shell.main.thread
	spy := &benchmarkPagingSpy{Backend: thread.backend}
	thread.backend = spy
	thread.conv = domain.Conversation{ID: "bench-conv-009"}
	thread.benchmarkPageGate = true
	thread.requestOlder()
	thread.requestNewer()
	if spy.older != 0 || spy.newer != 0 {
		t.Fatal("benchmark page gate made an automatic request")
	}
	thread.benchmarkAllowOlder = true
	thread.requestOlder()
	thread.requestOlder()
	if spy.older != 1 || thread.benchmarkAllowOlder {
		t.Fatal("older page step did not consume exactly one allowance")
	}
	thread.benchmarkAllowNewer = true
	thread.requestNewer()
	thread.requestNewer()
	if spy.newer != 1 || thread.benchmarkAllowNewer {
		t.Fatal("newer page step did not consume exactly one allowance")
	}
	thread.olderRequested, thread.newerRequested = false, false
	thread.requestOlder()
	thread.requestNewer()
	if spy.older != 1 || spy.newer != 1 {
		t.Fatal("page completion cascaded without a new deliberate step")
	}
	thread.benchmarkPageGate = false
	thread.requestNewer()
	if spy.newer != 2 {
		t.Fatal("normal UI paging path was changed")
	}
}

func TestBenchmarkProgrammaticActionsRequireExactSyntheticList(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, ExtraConversations: config.CacheMaxConversations - 3})
	h.waitReady()
	actions := &BenchmarkProgrammaticActions{shell: h.shell, do: func(f func()) {
		h.queue.drain()
		f()
	}}
	if actions.Open(0) {
		t.Fatal("accepted a nonsynthetic first conversation")
	}
	if actions.Open(10) || actions.Open(-1) || actions.Scroll(true) {
		t.Fatal("accepted an out-of-range open or scroll without synthetic thread 009")
	}
	list := h.shell.main.list
	if len(list.items) != config.CacheMaxConversations {
		t.Fatalf("fixture has %d conversations", len(list.items))
	}
	for i := 0; i < benchmarkOpenCount; i++ {
		list.items[i].ID = fmt.Sprintf("bench-conv-%03d", i)
	}
	list.list.Refresh()
	if !actions.Open(0) || h.shell.main.thread.convID() != "bench-conv-000" {
		t.Fatal("did not select the exact first synthetic thread")
	}
	if actions.PrepareOpen(0) {
		t.Fatal("accepted a thread with no rendered synthetic messages")
	}
}
