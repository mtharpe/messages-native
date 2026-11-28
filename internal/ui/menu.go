package ui

import (
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// accountMenu holds the "Log out…" and "Clear local cache…" items. Both ask
// for confirmation, and both are disabled while unpaired.
type accountMenu struct {
	shell      *shell
	menu       *fyne.Menu
	logout     *fyne.MenuItem
	clearCache *fyne.MenuItem
	// confirm is the dialog on screen, if any, and body its text (tests
	// confirm through them).
	confirm *dialog.ConfirmDialog
	body    string
}

func newAccountMenu(s *shell) *accountMenu {
	m := &accountMenu{shell: s}
	m.logout = fyne.NewMenuItem(logoutItem, m.askLogout)
	m.clearCache = fyne.NewMenuItem(clearCacheItem, m.askClearCache)
	m.menu = fyne.NewMenu(accountMenuTitle, m.logout, m.clearCache)
	return m
}

// setPaired enables the items only while a session exists.
func (m *accountMenu) setPaired(paired bool) {
	if m.logout.Disabled == !paired {
		return
	}
	m.logout.Disabled, m.clearCache.Disabled = !paired, !paired
	m.menu.Refresh()
}

func (m *accountMenu) askLogout() {
	m.ask(logoutTitle, logoutBody, logoutConfirm, m.shell.backend.Logout)
}

func (m *accountMenu) askClearCache() {
	m.ask(clearTitle, clearBody, clearConfirm, m.shell.backend.ClearCache)
}

// ask shows a confirmation that also states how many unsent messages the
// action would lose. If more were queued while the dialog was open, it asks
// again with the new count instead of acting.
func (m *accountMenu) ask(title, body, confirmLabel string, action func()) {
	if m.shell.window == nil {
		return
	}
	pending := m.shell.backend.PendingOutbox()
	text := body
	if lost := pendingText(pending); lost != "" {
		text += "\n\n" + lost
	}
	d := dialog.NewConfirm(title, text, func(ok bool) {
		m.confirm = nil
		if !ok {
			return
		}
		if m.shell.backend.PendingOutbox() > pending {
			m.ask(title, body, confirmLabel, action)
			return
		}
		action()
	}, m.shell.window)
	d.SetConfirmText(confirmLabel)
	d.SetConfirmImportance(widget.DangerImportance)
	m.confirm, m.body = d, text
	d.Show()
}

// pendingText is the warning about queued messages, or "" when there are none.
func pendingText(n int) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return pendingOneText
	default:
		return strconv.Itoa(n) + pendingManyText
	}
}
