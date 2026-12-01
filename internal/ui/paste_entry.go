package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// pasteEntry is the masked field the Google cookies are pasted into
// (docs/security.md R-GA-3). It is a password entry:
//   - masked, and without the show-password button (an empty ActionItem
//     replaces it);
//   - no Copy or Cut (blocked here as well as by Fyne for concealed text);
//   - never prefilled, and it reads the clipboard only on the user's own
//     paste;
//   - wipe empties it with SetText, which also clears Fyne's undo history
//     (F13), so Undo cannot bring the paste back.
//
// A single-line entry turns the newlines of a pasted multi-line cURL command
// into spaces; the parser reads either.
type pasteEntry struct {
	widget.Entry
}

func newPasteEntry() *pasteEntry {
	e := &pasteEntry{}
	e.Password = true
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewPasswordEntry
	e.PlaceHolder = pasteHint
	noReveal := canvas.NewRectangle(nil)
	noReveal.Hide()
	e.ActionItem = noReveal
	e.ExtendBaseWidget(e)
	return e
}

// TypedShortcut drops Copy and Cut: the paste never leaves the field.
func (e *pasteEntry) TypedShortcut(s fyne.Shortcut) {
	switch s.(type) {
	case *fyne.ShortcutCopy, *fyne.ShortcutCut:
		return
	}
	e.Entry.TypedShortcut(s)
}

// take returns the paste as bytes for the backend, which zeroes them, and
// empties the field and its undo history. Go strings cannot be zeroed: the
// field's own copy is dropped and left to the GC (ADR §14.3, T8 scope).
func (e *pasteEntry) take() []byte {
	paste := []byte(e.Text)
	e.wipe()
	return paste
}

// wipe empties the field and its undo history.
func (e *pasteEntry) wipe() {
	e.SetText("")
}
