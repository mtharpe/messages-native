package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
)

// composerMaxRows is how tall the entry grows before it scrolls.
const composerMaxRows = 5

// composer is the message entry and Send button under the thread. It is
// enabled whenever the app is paired, online or not: offline messages go to
// the outbox (ADR §11.5).
type composer struct {
	backend  view.Backend
	root     *fyne.Container
	entry    *submitEntry
	send     *widget.Button
	convID   string
	paired   bool
	activity activitySink // told on typing
}

func newComposer(backend view.Backend) *composer {
	c := &composer{backend: backend}
	c.entry = newSubmitEntry(c.submit)
	c.entry.SetPlaceHolder(composerHint)
	c.entry.SetMinRowsVisible(1)
	c.entry.OnChanged = func(string) {
		c.activity.note()
		c.sync()
	}
	c.send = widget.NewButtonWithIcon("", fynetheme.MailSendIcon(), c.submit)
	c.send.Importance = widget.HighImportance
	c.root = container.NewPadded(container.NewBorder(nil, nil, nil, c.send, c.entry))
	c.sync()
	return c
}

func (c *composer) object() fyne.CanvasObject { return c.root }

// setConversation targets a conversation; the draft is not kept (drafts are
// never cached, ADR §11.4).
func (c *composer) setConversation(convID string) {
	if convID != c.convID {
		c.entry.SetText("")
	}
	c.convID = convID
	c.sync()
}

// setPaired enables or disables composing.
func (c *composer) setPaired(paired bool) {
	c.paired = paired
	c.sync()
}

func (c *composer) canSend() bool {
	return c.paired && c.convID != "" && strings.TrimSpace(c.entry.Text) != ""
}

func (c *composer) submit() {
	if !c.canSend() {
		return
	}
	text := c.entry.Text
	c.entry.SetText("")
	c.backend.Send(c.convID, text)
}

// sync applies enabled states and grows the entry with its line count.
func (c *composer) sync() {
	if c.paired && c.convID != "" {
		c.entry.Enable()
	} else {
		c.entry.Disable()
	}
	if c.canSend() {
		c.send.Enable()
	} else {
		c.send.Disable()
	}
	rows := min(max(strings.Count(c.entry.Text, "\n")+1, 1), composerMaxRows)
	c.entry.SetMinRowsVisible(rows)
	c.root.Refresh()
}
