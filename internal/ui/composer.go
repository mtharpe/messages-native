package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// composerMaxRows is how tall the entry grows before it scrolls.
const composerMaxRows = 5

// composer is the message entry and Send button under the thread. It is
// enabled while paired and active, online or not: offline messages go to the
// outbox, while a paused machine cannot queue a new send (ADR §15.4).
type composer struct {
	backend    view.Backend
	root       *fyne.Container
	entry      *submitEntry
	send       *widget.Button
	hint       *widget.Label
	convID     string
	paired     bool
	paused     bool
	takingOver bool
	activity   activitySink // told on typing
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
	c.hint = widget.NewLabel("")
	c.hint.Hide()
	c.root = container.NewPadded(container.NewBorder(c.hint, nil, nil, c.send, c.entry))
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

// setStatus applies the connection gate and gives paused/take-over states a
// visible hint even when a draft already fills the entry.
func (c *composer) setStatus(st view.Status) {
	c.paired = st.Paired
	c.paused = st.State == domain.StateActiveElsewhere
	c.takingOver = st.State == domain.StateTakingOver
	switch {
	case c.paused:
		c.hint.SetText(view.PausedComposerHint)
		c.hint.Show()
		c.entry.SetPlaceHolder(view.PausedComposerHint)
	case c.takingOver:
		c.hint.SetText(statusTakingOver)
		c.hint.Show()
		c.entry.SetPlaceHolder(statusTakingOver)
	default:
		c.hint.Hide()
		c.entry.SetPlaceHolder(composerHint)
	}
	c.sync()
}

func (c *composer) canSend() bool {
	return c.paired && !c.paused && !c.takingOver && c.convID != "" && strings.TrimSpace(c.entry.Text) != ""
}

func (c *composer) submit() {
	if !c.canSend() {
		return
	}
	// A backend pause can arrive before the queued UI StatusChanged callback.
	// Keep the draft if Send would reject it under the current status.
	status := c.backend.Status()
	if !status.Paired || status.State == domain.StateActiveElsewhere || status.State == domain.StateTakingOver {
		return
	}
	text := c.entry.Text
	if c.backend.Send(c.convID, text) {
		c.entry.SetText("")
	}
}

// sync applies enabled states and grows the entry with its line count.
func (c *composer) sync() {
	if c.paired && !c.paused && !c.takingOver && c.convID != "" {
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
