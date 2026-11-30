package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// rowHolder is a list template that carries its row, so UpdateItem can reach
// the row by type assertion. Fyne pools templates in a sync.Pool and drops
// them on a full refresh; keeping no side map lets the GC reclaim them.
type rowHolder[R any] struct {
	widget.BaseWidget
	row     R
	content fyne.CanvasObject
	// onSecondary, when set, handles a right click (context menu).
	onSecondary func(*fyne.PointEvent)
	// onTap handles a left click. It is needed as soon as the holder is
	// SecondaryTappable: the GL driver then delivers EVERY click to the
	// holder, not to the list item underneath, so a holder without Tapped
	// would swallow the click that selects the row.
	onTap func()
}

var (
	_ fyne.SecondaryTappable = (*rowHolder[int])(nil)
	_ fyne.Tappable          = (*rowHolder[int])(nil)
)

// Tapped forwards a left click to onTap.
func (h *rowHolder[R]) Tapped(*fyne.PointEvent) {
	if h.onTap != nil {
		h.onTap()
	}
}

// TappedSecondary forwards a right click to onSecondary.
func (h *rowHolder[R]) TappedSecondary(ev *fyne.PointEvent) {
	if h.onSecondary != nil {
		h.onSecondary(ev)
	}
}

func newRowHolder[R any](row R, content fyne.CanvasObject) *rowHolder[R] {
	h := &rowHolder[R]{row: row, content: content}
	h.ExtendBaseWidget(h)
	return h
}

func (h *rowHolder[R]) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(h.content)
}

// holderRow returns the row of a template made by newRowHolder.
func holderRow[R any](o fyne.CanvasObject) (R, bool) {
	h, ok := o.(*rowHolder[R])
	if !ok {
		var zero R
		return zero, false
	}
	return h.row, true
}
