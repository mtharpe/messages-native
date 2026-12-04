package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/domain"
	mntheme "messages-native/internal/ui/theme"
)

// conversationList is the virtualised list on the left: only visible rows
// exist as widgets, whatever the number of conversations. When conversations
// are pinned, the pinned header is item 0, so it scrolls away with the list
// (docs/architecture.md §12); pinned conversations are not repeated below.
type conversationList struct {
	root     *fyne.Container
	list     *widget.List
	empty    *widget.Label
	header   *pinnedHeader
	items    []domain.Conversation // the unpinned conversations, in order
	selected string
	now      func() time.Time
	onSelect func(domain.Conversation)
	// onMenu shows the context menu of a conversation at a position.
	onMenu func(domain.Conversation, *fyne.PointEvent)

	headerSlot           *fyne.Container         // the row slot holding the header, if any
	rowHeight            float32                 // height of a plain row, restored on item 0
	activity             activitySink            // told when rows are bound (scrolling)
	firstBenchmarkRow    func(fyne.CanvasObject) // opt-in synthetic benchmark geometry only
	benchmarkRowReported bool
	benchmarkRows        map[fyne.CanvasObject]int // opt-in completed-list proof only
	// photos shows contact photos in rows (config.AvatarsInList); off, rows
	// keep initials and the backend is never asked.
	photos bool
	photo  photoSource
}

// convTemplate is a list row: a conversation row, or the pinned header when
// it is item 0.
type convTemplate struct {
	row  *conversationRow
	slot *fyne.Container
	id   widget.ListItemID // the list item this template shows now
}

func newConversationList(now func() time.Time, header *pinnedHeader,
	onSelect func(domain.Conversation), onMenu func(domain.Conversation, *fyne.PointEvent)) *conversationList {
	l := &conversationList{now: now, header: header, onSelect: onSelect, onMenu: onMenu}
	l.rowHeight = newConversationRow().root.MinSize().Height
	l.list = widget.NewList(l.length, l.createItem, l.updateItem)
	l.list.HideSeparators = true
	l.list.OnSelected = l.selectedIndex
	l.empty = widget.NewLabel(emptyListText)
	l.empty.Alignment = fyne.TextAlignCenter
	bg := newThemedRect(mntheme.ColorNameSidebar, "")
	l.root = container.NewStack(bg, l.list, container.NewCenter(l.empty))
	return l
}

func (l *conversationList) object() fyne.CanvasObject { return l.root }

// offset is 1 when item 0 is the pinned header.
func (l *conversationList) offset() int {
	if len(l.header.pins) > 0 {
		return 1
	}
	return 0
}

func (l *conversationList) length() int { return len(l.items) + l.offset() }

func (l *conversationList) createItem() fyne.CanvasObject {
	t := &convTemplate{row: newConversationRow(), slot: container.NewStack()}
	h := newRowHolder(t, container.NewStack(t.row.root, t.slot))
	h.onTap = func() { // a left click selects the row
		if t.id < l.offset() {
			return // empty space in the pinned header row: keep the selection
		}
		l.list.Select(t.id)
	}
	h.onSecondary = func(ev *fyne.PointEvent) {
		if !t.row.root.Hidden {
			l.onMenu(t.row.conv, ev)
		}
	}
	return h
}

func (l *conversationList) updateItem(id widget.ListItemID, o fyne.CanvasObject) {
	l.activity.note()
	if l.benchmarkRows != nil {
		delete(l.benchmarkRows, o)
	}
	t, ok := holderRow[*convTemplate](o)
	if !ok {
		return
	}
	t.id = id
	if id == 0 && l.offset() == 1 {
		t.row.root.Hide()
		l.placeHeader(t.slot)
		return
	}
	if l.headerSlot == t.slot {
		t.slot.Objects = nil // this pooled row no longer shows the header
		l.headerSlot = nil
	}
	i := id - l.offset()
	if i < 0 || i >= len(l.items) {
		return
	}
	t.row.root.Show()
	t.row.set(l.items[i], l.now())
	if l.benchmarkRows != nil {
		l.benchmarkRows[o] = id
	}
	if id == 0 && l.firstBenchmarkRow != nil && !l.benchmarkRowReported {
		l.benchmarkRowReported = true
		row := o
		fyne.Do(func() { l.firstBenchmarkRow(row) }) // after the list lays out this row
	}
	if l.photos {
		t.row.avatar.setPhoto(l.photo.photoOf(l.items[i]))
	}
}

// placeHeader moves the single header widget into slot.
func (l *conversationList) placeHeader(slot *fyne.Container) {
	if l.headerSlot == slot {
		return
	}
	if l.headerSlot != nil {
		l.headerSlot.Objects = nil
		l.headerSlot.Refresh()
	}
	slot.Objects = []fyne.CanvasObject{l.header.object()}
	slot.Refresh()
	l.headerSlot = slot
}

func (l *conversationList) selectedIndex(id widget.ListItemID) {
	i := id - l.offset()
	if i < 0 || i >= len(l.items) {
		l.list.Unselect(id) // the header row is not selectable
		return
	}
	conv := l.items[i]
	if conv.ID == l.selected {
		return
	}
	l.selected = conv.ID
	l.onSelect(conv)
}

// update replaces the conversations: pins go to the header, the rest to the
// list (already sorted by the backend). The selection follows its
// conversation when the order changes.
func (l *conversationList) update(convs, pins []domain.Conversation, open string) {
	l.header.update(pins, open)
	if l.benchmarkRows != nil {
		clear(l.benchmarkRows)
	}
	l.items = withoutPinned(convs, pins)
	l.empty.Hidden = len(convs) > 0
	headerHeight := l.rowHeight
	if l.offset() == 1 {
		headerHeight = l.header.object().MinSize().Height
	}
	l.list.SetItemHeight(0, headerHeight)
	l.list.Refresh()
	l.empty.Refresh()
	l.syncSelection()
}

// syncSelection keeps the list selection on l.selected after a change.
func (l *conversationList) syncSelection() {
	if l.selected == "" {
		return
	}
	for i, c := range l.items {
		if c.ID == l.selected {
			l.list.Select(i + l.offset()) // same ID: selectedIndex ignores it
			return
		}
	}
	l.clearSelection()
}

// clearSelection drops the list selection (a pinned conversation is open).
func (l *conversationList) clearSelection() {
	l.selected = ""
	l.list.UnselectAll()
}

// conversation returns the current copy of a listed or pinned conversation.
func (l *conversationList) conversation(id string) (domain.Conversation, bool) {
	for _, c := range l.items {
		if c.ID == id {
			return c, true
		}
	}
	return l.header.conversation(id)
}

// avatarChanged re-binds the row of convID if it is visible; a row out of
// view gets its photo when it is bound again.
func (l *conversationList) avatarChanged(convID string) {
	if !l.photos {
		return
	}
	for i, c := range l.items {
		if c.ID == convID {
			l.list.RefreshItem(i + l.offset())
			return
		}
	}
}
