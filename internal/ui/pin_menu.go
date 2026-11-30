package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// pinMenuItems are the context-menu entries for a conversation. The phone's
// pin cannot be changed from here, so every change is labelled as local
// (docs/architecture.md §12).
func (v *mainView) pinMenuItems(conv domain.Conversation) []*fyne.MenuItem {
	id := conv.ID
	if _, pinned := v.pinned.conversation(id); !pinned {
		if v.headerFull() {
			full := fyne.NewMenuItem(pinFullText, nil)
			full.Disabled = true // the Controller would accept it, but it could not show
			return []*fyne.MenuItem{full}
		}
		return []*fyne.MenuItem{fyne.NewMenuItem(pinLocalText, func() { v.backend.SetPinned(id, true) })}
	}
	if v.backend.IsLocalPin(id) {
		note := fyne.NewMenuItem(pinnedLocalNote, nil)
		note.Disabled = true
		return []*fyne.MenuItem{note, fyne.NewMenuItem(unpinText, func() { v.backend.SetPinned(id, false) })}
	}
	return []*fyne.MenuItem{fyne.NewMenuItem(unpinLocalText, func() { v.backend.SetPinned(id, false) })}
}

// showPinMenu opens the context menu of conv at the pointer.
func (v *mainView) showPinMenu(conv domain.Conversation, ev *fyne.PointEvent) {
	c := fyne.CurrentApp().Driver().CanvasForObject(v.root)
	if c == nil {
		return
	}
	v.menu = fyne.NewMenu("", v.pinMenuItems(conv)...)
	widget.ShowPopUpMenuAtPosition(v.menu, c, ev.AbsolutePosition)
}

// headerFull reports that config.MaxPinned conversations are pinned: a new
// pin could not reach the header, so the UI does not offer it.
func (v *mainView) headerFull() bool { return len(v.pinned.pins) >= config.MaxPinned }

// togglePin pins or unpins the open conversation (Conversation menu,
// Ctrl+Shift+P), with the same local-only meaning as the context menu.
func (v *mainView) togglePin() {
	id := v.thread.convID()
	if id == "" {
		return
	}
	_, pinned := v.pinned.conversation(id)
	if !pinned && v.headerFull() {
		return
	}
	v.backend.SetPinned(id, !pinned)
}

// openPinState reports whether a conversation is open, whether it is pinned,
// and whether it could be pinned (the header is not full).
func (v *mainView) openPinState() (open, pinned, canPin bool) {
	id := v.thread.convID()
	if id == "" {
		return false, false, false
	}
	_, pinned = v.pinned.conversation(id)
	return true, pinned, pinned || !v.headerFull()
}
