package store

import (
	"fmt"
	"testing"
	"time"

	"messages-native/internal/domain"
)

var base = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func msg(conv string, i int) domain.Message {
	return domain.Message{ID: fmt.Sprintf("%s-%03d", conv, i), ConvID: conv, Text: fmt.Sprint(i), Timestamp: base.Add(time.Duration(i) * time.Second)}
}

func msgs(conv string, from, to int) []domain.Message {
	var out []domain.Message
	for i := from; i < to; i++ {
		out = append(out, msg(conv, i))
	}
	return out
}

func ids(ms []domain.Message) string {
	if len(ms) == 0 {
		return "[]"
	}
	return fmt.Sprintf("[%s..%s](%d)", ms[0].ID, ms[len(ms)-1].ID, len(ms))
}

func TestConversationsSortedAndCapped(t *testing.T) {
	w := newWindow(10, 3, 2)
	w.UpsertConversations([]domain.Conversation{{ID: "a", LastActivity: base}, {ID: "b", LastActivity: base.Add(time.Hour)}})
	w.UpsertConversations([]domain.Conversation{{ID: "c", LastActivity: base.Add(2 * time.Hour)}, {ID: "a", LastActivity: base.Add(3 * time.Hour), Name: "new"}})
	got := w.Conversations()
	if len(got) != 2 || got[0].ID != "a" || got[0].Name != "new" || got[1].ID != "c" {
		t.Fatalf("got %+v", got)
	}
	if _, ok := w.Conversation("b"); ok {
		t.Fatal("conversation beyond the cap kept")
	}
}

func TestSetThreadKeepsNewestUnderCap(t *testing.T) {
	w := newWindow(5, 3, 10)
	w.SetThread("c", msgs("c", 0, 8), false)
	got := w.Thread("c")
	if ids(got.Messages) != "[c-003..c-007](5)" || !got.HasOlder || got.HasNewer {
		t.Fatalf("got %s older=%v newer=%v", ids(got.Messages), got.HasOlder, got.HasNewer)
	}
}

func TestOlderThenNewerScroll(t *testing.T) {
	w := newWindow(5, 3, 10)
	w.SetThread("c", msgs("c", 6, 10), true)
	w.PrependOlder("c", msgs("c", 2, 6), true) // 8 messages: drops the newest 3
	got := w.Thread("c")
	if ids(got.Messages) != "[c-002..c-006](5)" || !got.HasNewer || !got.HasOlder {
		t.Fatalf("after older: %s newer=%v", ids(got.Messages), got.HasNewer)
	}
	// A live message newer than a truncated window waits for LoadNewer.
	if w.UpsertMessage(msg("c", 20)) {
		t.Fatal("live message inserted past a truncated window")
	}
	w.AppendNewer("c", msgs("c", 7, 10), false)
	got = w.Thread("c")
	if ids(got.Messages) != "[c-005..c-009](5)" || got.HasNewer || !got.HasOlder {
		t.Fatalf("after newer: %s newer=%v", ids(got.Messages), got.HasNewer)
	}
}

func TestLRUOfThreads(t *testing.T) {
	w := newWindow(5, 2, 10)
	w.SetThread("a", msgs("a", 0, 1), false)
	w.SetThread("b", msgs("b", 0, 1), false)
	w.SetThread("a", msgs("a", 0, 2), false) // a is now the most recent
	w.SetThread("c", msgs("c", 0, 1), false) // evicts b
	if w.Loaded("b") || !w.Loaded("a") || !w.Loaded("c") {
		t.Fatalf("LRU kept the wrong threads: a=%v b=%v c=%v", w.Loaded("a"), w.Loaded("b"), w.Loaded("c"))
	}
}

func TestLiveUpsertAndTmpIDFlow(t *testing.T) {
	w := newWindow(5, 3, 10)
	w.SetThread("c", msgs("c", 0, 5), false)
	if !w.UpsertMessage(msg("c", 5)) { // newest: the oldest is trimmed
		t.Fatal("live message not inserted")
	}
	got := w.Thread("c")
	if ids(got.Messages) != "[c-001..c-005](5)" || !got.HasOlder {
		t.Fatalf("got %s", ids(got.Messages))
	}
	if w.UpsertMessage(domain.Message{ID: "x", ConvID: "other"}) {
		t.Fatal("message for an unloaded thread inserted")
	}

	opt := domain.Message{ID: "tmp_1", TmpID: "tmp_1", ConvID: "c", Text: "hi", Timestamp: base.Add(time.Hour), FromMe: true, Status: domain.StatusSending}
	w.UpsertMessage(opt)
	m, ok := w.SetStatus("c", "tmp_1", "", domain.StatusSent)
	if !ok || m.Status != domain.StatusSent || m.ID != "tmp_1" {
		t.Fatalf("status by tmp ID: %+v", m)
	}
	m, ok = w.SetStatus("c", "tmp_1", "real-1", domain.StatusDelivered)
	if !ok || m.ID != "real-1" || m.TmpID != "tmp_1" || m.Status != domain.StatusDelivered {
		t.Fatalf("status with real ID: %+v", m)
	}
	if found, ok := w.Find("c", "tmp_1"); !ok || found.ID != "real-1" {
		t.Fatal("Find by tmp ID failed")
	}
	if !w.Remove("c", "real-1") || w.Remove("c", "real-1") {
		t.Fatal("Remove is not exact")
	}
}

func TestEchoBeforeStatusDoesNotDuplicate(t *testing.T) {
	w := newWindow(10, 3, 10)
	w.SetThread("c", nil, false)
	w.UpsertMessage(domain.Message{ID: "tmp_2", TmpID: "tmp_2", ConvID: "c", Timestamp: base, FromMe: true})
	w.UpsertMessage(domain.Message{ID: "real-2", TmpID: "tmp_2", ConvID: "c", Timestamp: base, FromMe: true, Status: domain.StatusSent})
	w.ReplaceTmpID("c", "tmp_2", "real-2")
	got := w.Thread("c").Messages
	if len(got) != 1 || got[0].ID != "real-2" {
		t.Fatalf("got %+v", got)
	}
	w.Clear()
	if w.Loaded("c") || len(w.Conversations()) != 0 {
		t.Fatal("Clear kept data")
	}
}
