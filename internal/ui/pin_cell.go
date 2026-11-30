package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/domain"
	mntheme "messages-native/internal/ui/theme"
)

// Pinned cell geometry (device-independent pixels).
const (
	pinCellPadding = 6
	pinNameGap     = 4
)

// pinCell is one pinned conversation in the header: a large initials avatar
// with an unread badge, and the name below. A click or Enter/Space opens the
// thread; a right click or Shift+F10 opens its context menu. It takes the
// keyboard focus with Tab.
type pinCell struct {
	widget.BaseWidget
	conv      domain.Conversation
	selected  bool
	focused   bool
	shiftDown bool
	onTap     func(domain.Conversation)
	onMenu    func(domain.Conversation, *fyne.PointEvent)

	highlight *themedRect
	avatar    *avatar
	dot       *themedRect
	name      *plainText
}

var (
	_ fyne.Focusable         = (*pinCell)(nil)
	_ fyne.SecondaryTappable = (*pinCell)(nil)
	_ desktop.Keyable        = (*pinCell)(nil)
)

func newPinCell(onTap func(domain.Conversation), onMenu func(domain.Conversation, *fyne.PointEvent)) *pinCell {
	c := &pinCell{
		onTap:     onTap,
		onMenu:    onMenu,
		highlight: newThemedRect(fynetheme.ColorNameSelection, fynetheme.SizeNameSelectionRadius),
		avatar:    newAvatarSized(mntheme.SizeNamePinnedAvatar),
		dot:       newThemedRect(fynetheme.ColorNamePrimary, mntheme.SizeNameUnreadDotRadius),
		name:      newPlainText(fynetheme.ColorNameForeground, fynetheme.SizeNameCaptionText).truncating(),
	}
	c.name.seg.Style.Alignment = fyne.TextAlignCenter
	c.ExtendBaseWidget(c)
	return c
}

// set shows a conversation; all phone text goes through cleanLine.
func (c *pinCell) set(conv domain.Conversation, selected bool) {
	c.conv, c.selected = conv, selected
	name := cleanLine(conv.Name)
	c.avatar.set(conv.ID, name)
	c.name.set(name, fynetheme.ColorNameForeground, conv.Unread)
	c.dot.Hidden = !conv.Unread
	c.showHighlight()
}

// showHighlight marks the open conversation and the keyboard focus.
func (c *pinCell) showHighlight() {
	fill := fyne.ThemeColorName(fynetheme.ColorNameSelection)
	if c.focused {
		fill = fynetheme.ColorNameFocus
	}
	c.highlight.setColors(fill, "")
	c.highlight.Hidden = !c.selected && !c.focused
	c.Refresh()
}

// Tapped opens the conversation.
func (c *pinCell) Tapped(*fyne.PointEvent) { c.onTap(c.conv) }

// TappedSecondary opens the context menu where the user right-clicked.
func (c *pinCell) TappedSecondary(ev *fyne.PointEvent) { c.onMenu(c.conv, ev) }

// FocusGained shows the focus.
func (c *pinCell) FocusGained() { c.focused = true; c.showHighlight() }

// FocusLost hides the focus and forgets Shift (released while unfocused).
func (c *pinCell) FocusLost() { c.focused, c.shiftDown = false, false; c.showHighlight() }

// TypedRune ignores text input.
func (c *pinCell) TypedRune(rune) {}

// TypedKey opens the conversation on Enter or Space, and the context menu
// on Shift+F10 (the desktop convention for a keyboard context menu).
func (c *pinCell) TypedKey(ev *fyne.KeyEvent) {
	switch {
	case ev.Name == fyne.KeyReturn || ev.Name == fyne.KeyEnter || ev.Name == fyne.KeySpace:
		c.onTap(c.conv)
	case ev.Name == fyne.KeyF10 && c.shiftDown:
		c.openMenuFromKeyboard()
	}
}

// KeyDown tracks Shift: the driver sends Shift+F10 as a plain F10 key.
func (c *pinCell) KeyDown(ev *fyne.KeyEvent) {
	if ev.Name == desktop.KeyShiftLeft || ev.Name == desktop.KeyShiftRight {
		c.shiftDown = true
	}
}

// KeyUp is the counterpart of KeyDown.
func (c *pinCell) KeyUp(ev *fyne.KeyEvent) {
	if ev.Name == desktop.KeyShiftLeft || ev.Name == desktop.KeyShiftRight {
		c.shiftDown = false
	}
}

// openMenuFromKeyboard shows the context menu at the cell's centre.
func (c *pinCell) openMenuFromKeyboard() {
	if fyne.CurrentApp().Driver().CanvasForObject(c) == nil {
		return // scrolled out of the window: no position to open at
	}
	size := c.Size()
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(c).AddXY(size.Width/2, size.Height/2)
	c.onMenu(c.conv, &fyne.PointEvent{AbsolutePosition: at})
}

func (c *pinCell) CreateRenderer() fyne.WidgetRenderer {
	return &pinCellRenderer{cell: c}
}

type pinCellRenderer struct{ cell *pinCell }

func (r *pinCellRenderer) Layout(size fyne.Size) {
	c := r.cell
	c.highlight.Resize(size)
	d := mntheme.SizeOf(mntheme.SizeNamePinnedAvatar)
	ax := (size.Width - d) / 2
	c.avatar.Resize(fyne.NewSquareSize(d))
	c.avatar.Move(fyne.NewPos(ax, pinCellPadding))
	dot := mntheme.SizeOf(mntheme.SizeNameUnreadDot)
	c.dot.Resize(fyne.NewSquareSize(dot))
	c.dot.Move(fyne.NewPos(ax+d-dot, pinCellPadding))
	nh := c.name.MinSize().Height
	c.name.Resize(fyne.NewSize(size.Width-2*pinCellPadding, nh))
	c.name.Move(fyne.NewPos(pinCellPadding, pinCellPadding+d+pinNameGap))
}

func (r *pinCellRenderer) MinSize() fyne.Size {
	d := mntheme.SizeOf(mntheme.SizeNamePinnedAvatar)
	return fyne.NewSize(d+2*pinCellPadding, 2*pinCellPadding+d+pinNameGap+r.cell.name.MinSize().Height)
}

func (r *pinCellRenderer) Objects() []fyne.CanvasObject {
	c := r.cell
	return []fyne.CanvasObject{c.highlight, c.avatar, c.dot, c.name.RichText}
}

func (r *pinCellRenderer) Refresh() {
	for _, o := range r.Objects() {
		o.Refresh()
	}
}

func (r *pinCellRenderer) Destroy() {}
