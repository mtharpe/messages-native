package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
)

// clickAt delivers a left click the way the GL driver does: to the deepest,
// top-most object under the pointer that is Tappable, SecondaryTappable,
// DoubleTappable, Focusable or Mouseable, calling Tapped only if that object
// implements it. (fyne/test.TapCanvas only looks for Tappable objects, so it
// cannot catch a widget that swallows the primary click.)
func clickAt(t *testing.T, w fyne.Window, pos fyne.Position) {
	t.Helper()
	target, local := driverTarget(w.Canvas().Content(), pos, fyne.NewPos(0, 0))
	if target == nil {
		t.Fatalf("nothing clickable at %v", pos)
	}
	if tap, ok := target.(fyne.Tappable); ok {
		tap.Tapped(&fyne.PointEvent{AbsolutePosition: pos, Position: local})
	}
}

func clickMatches(o fyne.CanvasObject) bool {
	switch o.(type) {
	case fyne.Tappable, fyne.SecondaryTappable, fyne.DoubleTappable, fyne.Focusable, desktop.Mouseable:
		return true
	}
	return false
}

// driverTarget walks the tree top-most first and returns the deepest match.
func driverTarget(o fyne.CanvasObject, pos, origin fyne.Position) (fyne.CanvasObject, fyne.Position) {
	if o == nil || !o.Visible() {
		return nil, fyne.Position{}
	}
	at := origin.Add(o.Position())
	size := o.Size()
	if pos.X < at.X || pos.Y < at.Y || pos.X >= at.X+size.Width || pos.Y >= at.Y+size.Height {
		return nil, fyne.Position{}
	}
	var children []fyne.CanvasObject
	switch v := o.(type) {
	case *fyne.Container:
		children = v.Objects
	case fyne.Widget:
		children = cacheRenderer(v).Objects()
	}
	for i := len(children) - 1; i >= 0; i-- {
		if found, local := driverTarget(children[i], pos, at); found != nil {
			return found, local
		}
	}
	if clickMatches(o) {
		return o, pos.Subtract(at)
	}
	return nil, fyne.Position{}
}

// TestRegression_ClickOpensConversation: a left click on a list row must open
// its thread (QA found the click swallowed by the right-click holder).
func TestRegression_ClickOpensConversation(t *testing.T) {
	for _, pins := range []int{0, 3} {
		h := pinHarness(t, pins)
		h.queue.drain()
		l := h.shell.main.list
		rowIndex := l.offset() // the first conversation row
		target := l.items[0]
		pos := rowCenter(t, h, rowIndex)
		clickAt(t, h.window, pos)
		h.waitFor("the thread opened by the click", func() bool { return h.shell.main.thread.convID() == target.ID })
	}
}

// rowCenter finds the window position of the centre of list item id.
func rowCenter(t *testing.T, h *harness, id int) fyne.Position {
	t.Helper()
	l := h.shell.main.list
	var found fyne.CanvasObject
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if found != nil || o == nil {
			return
		}
		if tpl, ok := holderRow[*convTemplate](o); ok && tpl.id == id && o.Visible() && !tpl.row.root.Hidden {
			found = o
			return
		}
		switch v := o.(type) {
		case *fyne.Container:
			for _, c := range v.Objects {
				walk(c)
			}
		case fyne.Widget:
			for _, c := range cacheRenderer(v).Objects() {
				walk(c)
			}
		}
	}
	walk(l.root)
	if found == nil {
		t.Fatalf("row %d not on screen", id)
	}
	abs := fyne.CurrentApp().Driver().AbsolutePositionForObject(found)
	size := found.Size()
	return abs.AddXY(size.Width/2, size.Height/2)
}

// A click on empty space in the pinned header row keeps the open row selected.
func TestClickOnHeaderSpaceKeepsSelection(t *testing.T) {
	h := pinHarness(t, 1)
	l := h.shell.main.list
	clickAt(t, h.window, rowCenter(t, h, l.offset()))
	opened := l.items[0].ID
	h.waitFor("opened", func() bool { return h.shell.main.thread.convID() == opened })
	var header *rowHolder[*convTemplate]
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if hh, ok := o.(*rowHolder[*convTemplate]); ok && hh.row.id == 0 {
			header = hh
			return
		}
		switch v := o.(type) {
		case *fyne.Container:
			for _, c := range v.Objects {
				walk(c)
			}
		case fyne.Widget:
			for _, c := range cacheRenderer(v).Objects() {
				walk(c)
			}
		}
	}
	walk(l.root)
	if header == nil {
		t.Fatal("header row not rendered")
	}
	header.Tapped(&fyne.PointEvent{})
	h.queue.drain()
	if l.selected != opened {
		t.Fatalf("selection lost: %q", l.selected)
	}
}
