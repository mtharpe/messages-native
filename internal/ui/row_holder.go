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
