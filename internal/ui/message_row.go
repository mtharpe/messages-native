package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/domain"
	mntheme "messages-native/internal/ui/theme"
)

// Row geometry (device-independent pixels).
const (
	bubbleMaxFraction = 0.72 // of the thread width
	bubbleMaxWidth    = 560
	rowSidePadding    = 16
	rowVerticalGap    = 4
	metaGap           = 2
)

// messageRow is the list template for every thread row: a bubble with its
// status line and, for Failed messages, Resend and Delete. Loading rows use
// only the notice label. Text is always a plain widget.Label (R-IN-1);
// nothing in it is clickable (R-IN-2).
type messageRow struct {
	root    *fyne.Container
	sender  *plainText
	bubble  *themedRect
	body    *widget.Label
	meta    *plainText
	actions *fyne.Container
	notice  *widget.Label

	item    threadItem
	onRetry func(domain.Message)
	onDrop  func(domain.Message)
}

func newMessageRow(m *bubbleMeasurer, onRetry, onDrop func(domain.Message)) *messageRow {
	r := &messageRow{
		sender:  newMetaText(),
		bubble:  newThemedRect(mntheme.ColorNameBubbleIncoming, mntheme.SizeNameBubbleRadius),
		body:    widget.NewLabel(""),
		meta:    newMetaText(),
		notice:  widget.NewLabel(""),
		onRetry: onRetry,
		onDrop:  onDrop,
	}
	r.body.Wrapping = fyne.TextWrapWord
	r.notice.Alignment = fyne.TextAlignCenter
	r.actions = container.NewHBox() // buttons added on first need: ensureActions
	r.root = container.New(&messageRowLayout{row: r, measurer: m},
		r.sender.RichText, r.bubble, r.body, r.meta.RichText, r.actions, r.notice)
	return r
}

// set fills the template for an item.
// ensureActions creates the Resend and Delete buttons the first time this
// row shows a message waiting for the user. Most rows never do, and each
// icon button costs a renderer and a parsed SVG icon (memory budget).
func (r *messageRow) ensureActions() {
	if len(r.actions.Objects) > 0 {
		return
	}
	retry := widget.NewButtonWithIcon(resendLabel, fynetheme.ViewRefreshIcon(), func() { r.onRetry(r.item.msg) })
	drop := widget.NewButtonWithIcon(deleteLabel, fynetheme.DeleteIcon(), func() { r.onDrop(r.item.msg) })
	retry.Importance, drop.Importance = widget.LowImportance, widget.LowImportance
	r.actions.Objects = []fyne.CanvasObject{retry, drop}
}

func (r *messageRow) set(it threadItem, now time.Time) {
	r.item = it
	isMsg := it.kind == itemMessage
	r.notice.Hidden = isMsg
	r.bubble.Hidden, r.body.Hidden, r.meta.Hidden = !isMsg, !isMsg, !isMsg
	r.sender.Hidden = !it.showSender
	failed := isMsg && needsUser(it.msg)
	if failed {
		r.ensureActions()
	}
	r.actions.Hidden = !failed
	switch it.kind {
	case itemLoadOlder:
		r.notice.SetText(loadingOlderText)
	case itemLoadNewer:
		r.notice.SetText(loadingNewerText)
	default:
		r.fillMessage(it, now, failed)
	}
	r.root.Refresh()
}

func (r *messageRow) fillMessage(it threadItem, now time.Time, failed bool) {
	m := it.msg
	fill := fyne.ThemeColorName(mntheme.ColorNameBubbleIncoming)
	if m.FromMe {
		fill = mntheme.ColorNameBubbleOutgoing
	}
	var stroke fyne.ThemeColorName
	metaColor := fyne.ThemeColorName(mntheme.ColorNameMetaText)
	switch {
	case failed && m.Status == domain.StatusUnconfirmed:
		stroke, metaColor = fynetheme.ColorNameWarning, fynetheme.ColorNameWarning
	case failed:
		stroke, metaColor = mntheme.ColorNameBubbleFailed, fynetheme.ColorNameError
	}
	r.bubble.setColors(fill, stroke)
	r.body.SetText(m.Text) // cleaned by buildItems
	r.sender.set(m.SenderName, mntheme.ColorNameMetaText, false)
	r.meta.set(statusLine(m, bubbleTime(now, m.Timestamp)), metaColor, false)
}

// messageRowLayout places the parts on the left (incoming) or right (ours).
type messageRowLayout struct {
	row      *messageRow
	measurer *bubbleMeasurer
}

func (l *messageRowLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	r := l.row
	if r.item.kind != itemMessage {
		r.notice.Resize(fyne.NewSize(size.Width, r.notice.MinSize().Height))
		r.notice.Move(fyne.NewPos(0, (size.Height-r.notice.MinSize().Height)/2))
		return
	}
	fromMe := r.item.msg.FromMe
	place := func(o fyne.CanvasObject, s fyne.Size, y float32) float32 {
		x := float32(rowSidePadding)
		if fromMe {
			x = size.Width - rowSidePadding - s.Width
		}
		o.Resize(s)
		o.Move(fyne.NewPos(x, y))
		return y + s.Height
	}
	y := float32(rowVerticalGap)
	if r.item.showSender {
		y = place(r.sender.RichText, r.sender.MinSize(), y)
	}
	bubble := l.measurer.size(r.body.Text, maxBubbleWidth(size.Width))
	place(r.bubble, bubble, y)
	y = place(r.body, bubble, y) + metaGap
	y = place(r.meta.RichText, r.meta.MinSize(), y)
	if !r.actions.Hidden {
		place(r.actions, r.actions.MinSize(), y)
	}
}

// MinSize is the loading-row height; message rows get theirs from rowHeight.
func (l *messageRowLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, l.row.notice.MinSize().Height)
}

// maxBubbleWidth is the widest a bubble may be in a thread of that width.
func maxBubbleWidth(threadWidth float32) float32 {
	return max(min(threadWidth*bubbleMaxFraction, bubbleMaxWidth), 1)
}

// rowHeight is the list height of an item at that thread width. It mirrors
// messageRowLayout and uses the row template's fixed parts for their sizes.
func rowHeight(it threadItem, width float32, m *bubbleMeasurer, proto *messageRow) float32 {
	if it.kind != itemMessage {
		return proto.notice.MinSize().Height + 2*rowVerticalGap
	}
	h := float32(2*rowVerticalGap) + metaGap
	if it.showSender {
		h += proto.sender.MinSize().Height
	}
	h += m.size(it.msg.Text, maxBubbleWidth(width)).Height
	h += proto.meta.MinSize().Height
	if needsUser(it.msg) {
		h += proto.actions.MinSize().Height
	}
	return h
}
