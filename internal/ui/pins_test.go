package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"

	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

// pinsTotal is the preview's conversation count with pinnedExtras added.
const pinsTotal = 3 + pinnedExtras

func pinHarness(t *testing.T, pins int) *harness {
	t.Helper()
	h := newHarness(t, preview.Options{Paired: true, ExtraConversations: pinnedExtras, Pins: pins})
	h.waitFor("list and pins", func() bool {
		return h.shell.main != nil && len(h.shell.main.pinned.pins) == pins &&
			len(h.shell.main.list.items)+pins == pinsTotal
	})
	return h
}

func TestPinnedHeaderRows(t *testing.T) {
	cases := []struct{ pins, rows int }{{0, 0}, {1, 1}, {3, 1}, {4, 2}, {6, 2}}
	var oneRow float32
	for _, c := range cases {
		h := pinHarness(t, c.pins)
		l := h.shell.main.list
		if got := len(h.shell.main.pinned.grid.Objects); got != c.pins {
			t.Errorf("%d pins: %d cells", c.pins, got)
		}
		if (l.offset() == 1) != (c.pins > 0) || l.length() != pinsTotal-c.pins+l.offset() {
			t.Errorf("%d pins: offset %d, length %d", c.pins, l.offset(), l.length())
		}
		if c.pins == 0 {
			if !h.shell.main.pinned.root.Hidden {
				t.Error("no pins must mean no header")
			}
			continue
		}
		height := h.shell.main.pinned.object().MinSize().Height
		if c.rows == 1 {
			oneRow = height
		} else if oneRow > 0 && height <= oneRow {
			t.Errorf("%d pins: header %v not taller than one row %v", c.pins, height, oneRow)
		}
	}
}

func TestPinnedNotRepeatedAndHeaderInList(t *testing.T) {
	h := pinHarness(t, 3)
	for _, p := range h.shell.main.pinned.pins {
		for _, c := range h.shell.main.list.items {
			if c.ID == p.ID {
				t.Fatalf("%s is both pinned and listed", p.ID)
			}
		}
	}
	h.queue.drain()
	if h.shell.main.list.headerSlot == nil {
		t.Fatal("the header must be item 0 of the list, so it scrolls away with it")
	}
}

func TestOpenPinnedHighlightsAndClearsList(t *testing.T) {
	h := pinHarness(t, 3)
	m := h.shell.main
	m.list.list.Select(1) // first listed conversation (item 0 is the header)
	h.waitFor("list selection", func() bool { return m.list.selected != "" })
	cell := m.pinned.cells[1]
	cell.Tapped(nil)
	h.queue.drain()
	if m.list.selected != "" || !cell.selected || m.thread.convID() != cell.conv.ID {
		t.Fatal("opening a pin must clear the list selection and highlight the pin")
	}
}

func TestPinViaContextMenuIsLocal(t *testing.T) {
	h := pinHarness(t, 0)
	m := h.shell.main
	target := m.list.items[2]
	items := m.pinMenuItems(target)
	if len(items) != 1 || items[0].Label != pinLocalText {
		t.Fatalf("unpinned menu: %v", labels(items))
	}
	items[0].Action()
	h.waitFor("pinned", func() bool { _, ok := m.pinned.conversation(target.ID); return ok })
	items = m.pinMenuItems(target)
	if len(items) != 2 || items[0].Label != pinnedLocalNote || !items[0].Disabled || items[1].Label != unpinText {
		t.Fatalf("local pin menu: %v", labels(items))
	}
	items[1].Action()
	h.waitFor("unpinned", func() bool { _, ok := m.pinned.conversation(target.ID); return !ok })
}

func TestUnpinPhonePinIsLocal(t *testing.T) {
	h := pinHarness(t, 1)
	m := h.shell.main
	phonePin := m.pinned.pins[0]
	items := m.pinMenuItems(phonePin)
	if len(items) != 1 || items[0].Label != unpinLocalText {
		t.Fatalf("phone pin menu: %v", labels(items))
	}
	items[0].Action()
	h.waitFor("hidden here", func() bool { return len(m.pinned.pins) == 0 })
	items = m.pinMenuItems(phonePin)
	items[0].Action() // Pin again: back to the phone's state
	h.waitFor("pinned again", func() bool { return len(m.pinned.pins) == 1 })
	if h.backend.IsLocalPin(phonePin.ID) {
		t.Fatal("re-pinning a phone pin must drop the override, not add a local pin")
	}
}

func TestPinOfferedOnlyWhileHeaderHasRoom(t *testing.T) {
	h := pinHarness(t, config.MaxPinned)
	m := h.shell.main
	items := m.pinMenuItems(m.list.items[0])
	if len(items) != 1 || items[0].Label != pinFullText || !items[0].Disabled {
		t.Fatalf("full header menu: %v", labels(items))
	}
	m.list.list.Select(1) // item 0 is the header
	h.waitFor("open", func() bool { return m.thread.convID() != "" })
	h.queue.drain()
	if cm := h.shell.convMenu; !cm.pin.Disabled || cm.pin.Label != pinFullText {
		t.Fatalf("Conversation menu with a full header: %q disabled=%v", cm.pin.Label, cm.pin.Disabled)
	}
	unpinItems := m.pinMenuItems(m.pinned.pins[0])
	if unpinItems[len(unpinItems)-1].Disabled {
		t.Fatal("Unpin must stay available when the header is full")
	}
}

func TestAtMostSixPinned(t *testing.T) {
	h := pinHarness(t, config.MaxPinned)
	m := h.shell.main
	extra := m.list.items[0]
	h.backend.SetPinned(extra.ID, true)
	h.queue.drain()
	if len(m.pinned.pins) != config.MaxPinned || len(m.pinned.grid.Objects) != config.MaxPinned {
		t.Fatalf("%d pins shown, max %d", len(m.pinned.pins), config.MaxPinned)
	}
	if _, listed := m.list.conversation(extra.ID); !listed {
		t.Fatal("a 7th pin stays in the normal list")
	}
}

func TestPinCellKeyboard(t *testing.T) {
	h := pinHarness(t, 3)
	m := h.shell.main
	cell := m.pinned.cells[2]
	h.window.Canvas().Focus(cell)
	if !cell.focused || cell.highlight.Hidden {
		t.Fatal("focus must show on the cell")
	}
	cell.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	h.queue.drain()
	if m.thread.convID() != cell.conv.ID {
		t.Fatal("Enter must open the pinned conversation")
	}
	m.menu = nil
	cell.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	cell.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF10})
	cell.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	if m.menu == nil {
		t.Fatal("Shift+F10 must open the context menu")
	}
}

func TestConversationMenuTogglesPin(t *testing.T) {
	h := pinHarness(t, 0)
	cm := h.shell.convMenu
	if !cm.pin.Disabled {
		t.Fatal("no open conversation: the item must be disabled")
	}
	h.shell.main.list.list.Select(0)
	h.waitFor("open", func() bool { return h.shell.main.thread.convID() != "" })
	h.queue.drain()
	if cm.pin.Disabled || cm.pin.Label != pinOpenItem {
		t.Fatalf("item %q disabled=%v", cm.pin.Label, cm.pin.Disabled)
	}
	sc, ok := cm.pin.Shortcut.(*desktop.CustomShortcut)
	if !ok || sc.KeyName != fyne.KeyP {
		t.Fatal("Ctrl+Shift+P must be the shortcut")
	}
	cm.pin.Action()
	h.waitFor("pinned and relabelled", func() bool { return cm.pin.Label == unpinOpenItem })
}

func TestPinnedNamesAreClean(t *testing.T) {
	newThemedApp(t)
	cell := newPinCell(func(domain.Conversation) {}, func(domain.Conversation, *fyne.PointEvent) {})
	cell.set(domain.Conversation{ID: "x", Name: "‮evil​\nname"}, false)
	if cell.name.seg.Text != "evil name" || cell.avatar.initials != "EN" {
		t.Fatalf("name %q initials %q", cell.name.seg.Text, cell.avatar.initials)
	}
}

func labels(items []*fyne.MenuItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Label
	}
	return out
}

// The user's choice: a row with fewer than 3 pins is centred.
func TestPartialPinRowIsCentered(t *testing.T) {
	for _, pins := range []int{1, 2, 4} {
		h := pinHarness(t, pins)
		h.queue.drain()
		hdr := h.shell.main.pinned
		width := hdr.grid.Size().Width
		last := hdr.cells[pins-1]
		first := hdr.cells[(pins-1)/pinnedColumns*pinnedColumns] // first cell of the last row
		left := first.Position().X
		right := width - (last.Position().X + last.Size().Width)
		if d := left - right; d > 1 || d < -1 {
			t.Errorf("%d pins: last row not centred (left %v, right %v)", pins, left, right)
		}
	}
}
