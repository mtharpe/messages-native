package ui

import (
	"testing"

	"messages-native/internal/ui/preview"
)

func TestListSortedAndLive(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	items := h.shell.main.list.items
	for i := 1; i < len(items); i++ {
		if items[i].LastActivity.After(items[i-1].LastActivity) {
			t.Fatalf("list not sorted by last activity at %d", i)
		}
	}
	last := items[len(items)-1].ID
	if err := h.backend.Receive(last, "ping"); err != nil {
		t.Fatal(err)
	}
	h.waitFor("the conversation to move to the top", func() bool {
		top := h.shell.main.list.items[0]
		return top.ID == last && top.Unread && top.Preview == "ping"
	})
}

func TestUnreadRowIsBold(t *testing.T) {
	newThemedApp(t)
	row := newConversationRow()
	conv := testConversation("conv-x", "Alex Example", true)
	row.set(conv, fixedNow)
	if !row.name.seg.Style.TextStyle.Bold || !row.snippet.seg.Style.TextStyle.Bold {
		t.Fatal("unread row must be bold")
	}
	conv.Unread = false
	row.set(conv, fixedNow)
	if row.name.seg.Style.TextStyle.Bold {
		t.Fatal("read row must not be bold")
	}
	if row.avatar.initials != "AE" {
		t.Fatalf("initials = %q", row.avatar.initials)
	}
}

func TestListKeepsSelectionWhenReordered(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	opened := tv.convID()
	other := h.shell.main.list.items[len(h.shell.main.list.items)-1].ID
	if err := h.backend.Receive(other, "reorder"); err != nil {
		t.Fatal(err)
	}
	h.waitFor("the reorder", func() bool { return h.shell.main.list.items[0].ID == other })
	if tv.convID() != opened || h.shell.main.list.selected != opened {
		t.Fatal("the open conversation changed when the list reordered")
	}
}
