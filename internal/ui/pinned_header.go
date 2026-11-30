package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// pinnedColumns is the number of pins per row: one row for 1–3 pins, two
// rows for 4–6 (config.MaxPinned).
const pinnedColumns = 3

// pinnedHeader shows the pinned conversations as large avatars above the
// list. It holds at most config.MaxPinned cells, created once and reused.
type pinnedHeader struct {
	root  *fyne.Container
	grid  *fyne.Container
	cells []*pinCell
	pins  []domain.Conversation
	photo photoSource // pins always show photos when the backend has one
}

func newPinnedHeader(onOpen func(domain.Conversation), onMenu func(domain.Conversation, *fyne.PointEvent)) *pinnedHeader {
	h := &pinnedHeader{grid: container.New(&pinGridLayout{columns: pinnedColumns})}
	for range config.MaxPinned {
		h.cells = append(h.cells, newPinCell(onOpen, onMenu))
	}
	h.root = container.NewVBox(container.NewPadded(h.grid), widget.NewSeparator())
	h.root.Hide()
	return h
}

func (h *pinnedHeader) object() fyne.CanvasObject { return h.root }

// update shows up to maxPinned pins; no pins hides the header.
func (h *pinnedHeader) update(pins []domain.Conversation, selected string) {
	if len(pins) > config.MaxPinned {
		pins = pins[:config.MaxPinned]
	}
	h.pins = pins
	objs := make([]fyne.CanvasObject, 0, len(pins))
	for i, p := range pins {
		h.cells[i].set(p, p.ID == selected)
		h.cells[i].avatar.setPhoto(h.photo.photoOf(p))
		objs = append(objs, h.cells[i])
	}
	h.grid.Objects = objs
	h.grid.Refresh()
	h.root.Hidden = len(pins) == 0
	h.root.Refresh()
}

// avatarChanged re-reads the photo of a pinned conversation, if pinned.
func (h *pinnedHeader) avatarChanged(convID string) {
	for i, p := range h.pins {
		if p.ID == convID {
			h.cells[i].avatar.setPhoto(h.photo.photoOf(p))
		}
	}
}

// conversation returns a pinned conversation by ID.
func (h *pinnedHeader) conversation(id string) (domain.Conversation, bool) {
	for _, c := range h.pins {
		if c.ID == id {
			return c, true
		}
	}
	return domain.Conversation{}, false
}

// pinGridLayout lays cells out in rows of `columns` equal slots, and centres
// a row that has fewer cells (the user's choice: 1 or 2 pins, or the second
// row of 4 or 5, sit in the middle rather than on the left).
type pinGridLayout struct{ columns int }

func (l *pinGridLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	cellW := size.Width / float32(l.columns)
	rowH := l.rowHeight(objects)
	for i, o := range objects {
		row, col := i/l.columns, i%l.columns
		inRow := min(len(objects)-row*l.columns, l.columns)
		startX := (size.Width - float32(inRow)*cellW) / 2
		o.Resize(fyne.NewSize(cellW, rowH))
		o.Move(fyne.NewPos(startX+float32(col)*cellW, float32(row)*rowH))
	}
}

func (l *pinGridLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.Size{}
	}
	rows := (len(objects) + l.columns - 1) / l.columns
	var cellW float32
	for _, o := range objects {
		cellW = max(cellW, o.MinSize().Width)
	}
	return fyne.NewSize(cellW*float32(l.columns), l.rowHeight(objects)*float32(rows))
}

func (l *pinGridLayout) rowHeight(objects []fyne.CanvasObject) float32 {
	var h float32
	for _, o := range objects {
		h = max(h, o.MinSize().Height)
	}
	return h
}

// withoutPinned drops the pinned conversations from the list below the
// header, so each conversation shows once.
func withoutPinned(convs, pins []domain.Conversation) []domain.Conversation {
	if len(pins) == 0 {
		return convs
	}
	pinned := make(map[string]bool, len(pins))
	for _, p := range pins {
		pinned[p.ID] = true
	}
	out := make([]domain.Conversation, 0, len(convs))
	for _, c := range convs {
		if !pinned[c.ID] {
			out = append(out, c)
		}
	}
	return out
}
