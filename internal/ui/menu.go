package ui

import (
	"strconv"

	"fyne.io/fyne/v2"

	"messages-native/internal/app/view"
)

// accountMenu holds the "Log out…" and "Clear local cache…" items. Both ask
// for confirmation, and both are disabled while unpaired.
type accountMenu struct {
	shell      *shell
	menu       *fyne.Menu
	logout     *fyne.MenuItem
	clearCache *fyne.MenuItem
}

func newAccountMenu(s *shell) *accountMenu {
	m := &accountMenu{shell: s}
	m.logout = fyne.NewMenuItem(logoutItem, m.askLogout)
	m.clearCache = fyne.NewMenuItem(clearCacheItem, m.askClearCache)
	m.menu = fyne.NewMenu(accountMenuTitle, m.logout, m.clearCache)
	return m
}

// update enables the items while a session exists. "Log out…" also stays
// enabled while a saved session could not be deleted: logging out again is
// the retry (R-KC-5).
func (m *accountMenu) update(st view.Status) {
	logoutOff := !st.Paired && !st.HasBanner(view.BannerSessionDeleteFailed)
	clearOff := !st.Paired
	if m.logout.Disabled == logoutOff && m.clearCache.Disabled == clearOff {
		return
	}
	m.logout.Disabled, m.clearCache.Disabled = logoutOff, clearOff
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
	pending := m.shell.backend.PendingOutbox()
	text := body
	if lost := pendingText(pending); lost != "" {
		text += "\n\n" + lost
	}
	m.shell.confirmer.ask(title, text, confirmLabel, func() {
		if m.shell.backend.PendingOutbox() > pending {
			m.ask(title, body, confirmLabel, action)
			return
		}
		action()
	})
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
