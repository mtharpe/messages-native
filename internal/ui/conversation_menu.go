package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
)

// conversationMenu acts on the open conversation from the menu bar, so every
// action is reachable from the keyboard: Ctrl+Shift+P (Cmd on macOS) pins or
// unpins it.
type conversationMenu struct {
	shell *shell
	menu  *fyne.Menu
	pin   *fyne.MenuItem
}

func newConversationMenu(s *shell) *conversationMenu {
	m := &conversationMenu{shell: s}
	m.pin = fyne.NewMenuItem(pinOpenItem, m.togglePin)
	m.pin.Shortcut = &desktop.CustomShortcut{
		KeyName:  fyne.KeyP,
		Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift,
	}
	m.menu = fyne.NewMenu(conversationMenuTitle, m.pin)
	m.update()
	return m
}

func (m *conversationMenu) togglePin() {
	if m.shell.main != nil {
		m.shell.main.togglePin()
	}
}

// update labels the item for the open conversation and disables it when
// none is open.
func (m *conversationMenu) update() {
	open, pinned, canPin := false, false, false
	if m.shell.main != nil {
		open, pinned, canPin = m.shell.main.openPinState()
	}
	label := pinOpenItem
	switch {
	case pinned:
		label = unpinOpenItem
	case open && !canPin:
		label = pinFullText
	}
	disabled := !open || !canPin
	if m.pin.Label == label && m.pin.Disabled == disabled {
		return
	}
	m.pin.Label, m.pin.Disabled = label, disabled
	m.menu.Refresh()
}
