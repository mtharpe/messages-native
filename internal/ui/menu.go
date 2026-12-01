package ui

import (
	"strconv"

	"fyne.io/fyne/v2"

	"messages-native/internal/app/view"
)

// accountMenu holds the "Log out…" and "Clear local cache…" items. Both ask
// for confirmation; an unreadable preserved cache can be cleared unpaired.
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
	clearOff := !st.Paired && !st.PreservedCache
	if m.logout.Disabled == logoutOff && m.clearCache.Disabled == clearOff {
		return
	}
	m.logout.Disabled, m.clearCache.Disabled = logoutOff, clearOff
	m.menu.Refresh()
}

func (m *accountMenu) askLogout() {
	m.ask(logoutTitle, logoutBody, logoutConfirm, m.shell.backend.Status(), m.shell.backend.Logout, m.askLogout,
		func(st view.Status) bool { return st.Paired || st.HasBanner(view.BannerSessionDeleteFailed) })
}

func (m *accountMenu) askClearCache() {
	status := m.shell.backend.Status()
	body := clearBody
	if !status.Paired {
		body = clearUnpairedBody
	}
	m.ask(clearTitle, body, clearConfirm, status, m.shell.backend.ClearCache, m.askClearCache,
		func(st view.Status) bool { return st.Paired || st.PreservedCache })
}

// ask shows a confirmation that also states how many unsent messages the
// action would lose. A preserved cache may have an unknown count. Recheck
// both before acting so a new loss is never hidden behind an older warning.
func (m *accountMenu) ask(title, body, confirmLabel string, status view.Status,
	action, retry func(), canAct func(view.Status) bool) {
	pending := m.shell.backend.PendingOutbox()
	text := body
	if lost := pendingText(pending); lost != "" {
		text += "\n\n" + lost
	}
	if status.PreservedCache {
		text += "\n\n" + preservedOutboxText
	}
	m.shell.confirmer.ask(title, text, confirmLabel, func() {
		current := m.shell.backend.Status()
		if !canAct(current) {
			return
		}
		if current.PreservedCache != status.PreservedCache || current.Paired != status.Paired ||
			m.shell.backend.PendingOutbox() > pending {
			retry()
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
