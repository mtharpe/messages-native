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
// exist as widgets, whatever the number of conversations.
type conversationList struct {
	root     *fyne.Container
	list     *widget.List
	empty    *widget.Label
	items    []domain.Conversation
	selected string
	now      func() time.Time
	onSelect func(domain.Conversation)
}

func newConversationList(now func() time.Time, onSelect func(domain.Conversation)) *conversationList {
	l := &conversationList{now: now, onSelect: onSelect}
	l.list = widget.NewList(
		func() int { return len(l.items) },
		func() fyne.CanvasObject {
			row := newConversationRow()
			return newRowHolder(row, row.root)
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			if row, ok := holderRow[*conversationRow](o); ok && id < len(l.items) {
				row.set(l.items[id], l.now())
			}
		},
	)
	l.list.HideSeparators = true
	l.list.OnSelected = func(id widget.ListItemID) {
		if id >= len(l.items) {
			return
		}
		conv := l.items[id]
		if conv.ID == l.selected {
			return
		}
		l.selected = conv.ID
		l.onSelect(conv)
	}
	l.empty = widget.NewLabel(emptyListText)
	l.empty.Alignment = fyne.TextAlignCenter
	bg := newThemedRect(mntheme.ColorNameSidebar, "")
	l.root = container.NewStack(bg, l.list, container.NewCenter(l.empty))
	return l
}

func (l *conversationList) object() fyne.CanvasObject { return l.root }

// update replaces the items (already sorted by the backend) and keeps the
// selection on the same conversation even when it moves.
func (l *conversationList) update(convs []domain.Conversation) {
	l.items = convs
	l.empty.Hidden = len(convs) > 0
	l.list.Refresh()
	l.empty.Refresh()
	if l.selected == "" {
		return
	}
	for i, c := range convs {
		if c.ID == l.selected {
			l.list.Select(i) // same ID: OnSelected ignores it
			return
		}
	}
	l.selected = ""
	l.list.UnselectAll()
}

// conversation returns the current copy of a conversation by ID.
func (l *conversationList) conversation(id string) (domain.Conversation, bool) {
	for _, c := range l.items {
		if c.ID == id {
			return c, true
		}
	}
	return domain.Conversation{}, false
}
