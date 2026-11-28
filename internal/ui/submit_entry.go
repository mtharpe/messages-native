package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// submitEntry is a multi-line entry where Enter submits and Shift+Enter
// inserts a new line (Fyne's default is the reverse).
type submitEntry struct {
	widget.Entry
	onSubmit  func()
	shiftDown bool
}

var _ desktop.Keyable = (*submitEntry)(nil)

func newSubmitEntry(onSubmit func()) *submitEntry {
	e := &submitEntry{onSubmit: onSubmit}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.ExtendBaseWidget(e)
	return e
}

// TypedKey sends on a plain Enter. With Shift held, the Entry inserts a new
// line itself, since OnSubmitted is left unset.
func (e *submitEntry) TypedKey(key *fyne.KeyEvent) {
	if (key.Name == fyne.KeyReturn || key.Name == fyne.KeyEnter) && !e.shiftDown {
		e.onSubmit()
		return
	}
	e.Entry.TypedKey(key)
}

// FocusLost forgets Shift: a release while unfocused (Alt-Tab) never
// reaches KeyUp, and Enter would keep inserting new lines.
func (e *submitEntry) FocusLost() {
	e.shiftDown = false
	e.Entry.FocusLost()
}

// KeyDown tracks Shift, then lets the Entry handle selection keys.
func (e *submitEntry) KeyDown(key *fyne.KeyEvent) {
	if key.Name == desktop.KeyShiftLeft || key.Name == desktop.KeyShiftRight {
		e.shiftDown = true
	}
	e.Entry.KeyDown(key)
}

// KeyUp is the counterpart of KeyDown.
func (e *submitEntry) KeyUp(key *fyne.KeyEvent) {
	if key.Name == desktop.KeyShiftLeft || key.Name == desktop.KeyShiftRight {
		e.shiftDown = false
	}
	e.Entry.KeyUp(key)
}
