package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// confirmer shows the window's danger confirmations (log out, clear cache,
// resend an unconfirmed message). It keeps the dialog on screen and its
// text so tests can confirm through them.
type confirmer struct {
	window fyne.Window // nil until the shell is attached
	dialog *dialog.ConfirmDialog
	body   string
}

// ask shows title and body; onOK runs only if the user confirms.
func (c *confirmer) ask(title, body, okLabel string, onOK func()) {
	if c.window == nil {
		return
	}
	d := dialog.NewConfirm(title, body, func(ok bool) {
		c.dialog = nil
		if ok {
			onOK()
		}
	}, c.window)
	d.SetConfirmText(okLabel)
	d.SetConfirmImportance(widget.DangerImportance)
	c.dialog, c.body = d, body
	d.Show()
}
