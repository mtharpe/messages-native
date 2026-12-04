package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// measureSample gives the one-line parts of the height template a height.
const measureSample = "Ag"

// threadView is the right pane: header, then a virtualised list of bubbles.
// Only visible rows exist as widgets; the backend keeps ≤ 200 messages in
// RAM and the loading rows at each end page more in (ADR §11.7).
type threadView struct {
	backend view.Backend
	now     func() time.Time
	confirm confirmFunc

	root        *fyne.Container
	header      *fyne.Container
	avatar      *avatar
	title       *plainText
	list        *widget.List
	placeholder *widget.Label

	conv     domain.Conversation
	items    []threadItem
	heights  []float32
	width    float32
	measurer *bubbleMeasurer
	proto    *messageRow // sizes the fixed parts for rowHeight

	olderRequested, newerRequested bool
	refreshing                     bool                      // suppresses paging while refresh redraws
	fullRefreshes                  int                       // full list rebuilds (tests, diagnostics)
	activity                       activitySink              // told when rows are bound (scrolling)
	benchmarkRows                  map[fyne.CanvasObject]int // opt-in synthetic viewport proof only
	benchmarkPageGate              bool
	benchmarkAllowOlder            bool
	benchmarkAllowNewer            bool
}

// confirmFunc asks the user to confirm a risky action (title, body, button).
type confirmFunc func(title, body, okLabel string, onOK func())

func newThreadView(backend view.Backend, now func() time.Time, confirm confirmFunc) *threadView {
	t := &threadView{
		backend:  backend,
		now:      now,
		confirm:  confirm,
		measurer: newBubbleMeasurer(),
	}
	t.proto = newMessageRow(t.measurer, nil, nil)
	t.proto.sender.set(measureSample, "", false)
	t.proto.meta.set(measureSample, "", false)
	t.proto.notice.SetText(measureSample)
	t.proto.ensureActions() // rowHeight needs the buttons' height

	t.list = widget.NewList(
		func() int { return len(t.items) },
		func() fyne.CanvasObject {
			row := newMessageRow(t.measurer, t.resend, t.drop)
			return newRowHolder(row, row.root)
		},
		t.updateRow,
	)
	t.list.HideSeparators = true
	t.list.OnSelected = func(widget.ListItemID) { t.list.UnselectAll() } // rows are not selectable

	t.avatar = newAvatar()
	t.title = newPlainText(fynetheme.ColorNameForeground, fynetheme.SizeNameSubHeadingText).truncating()
	t.header = container.NewBorder(nil, widget.NewSeparator(), container.NewPadded(t.avatar), nil, t.title.RichText)
	t.placeholder = widget.NewLabel(noSelectionText)
	t.placeholder.Alignment = fyne.TextAlignCenter

	listArea := container.New(&widthWatcher{onWidth: t.setWidth}, t.list)
	t.root = container.NewStack(
		container.NewBorder(t.header, nil, nil, nil, listArea),
		container.NewCenter(t.placeholder),
	)
	t.showPlaceholder(true)
	return t
}

func (t *threadView) object() fyne.CanvasObject { return t.root }

func (t *threadView) showPlaceholder(on bool) {
	t.placeholder.Hidden = !on
	t.header.Hidden = on
	t.list.Hidden = on
	t.root.Refresh()
}

// open shows a conversation and asks the backend for its newest page.
func (t *threadView) open(conv domain.Conversation) {
	t.conv = conv
	if t.benchmarkRows != nil {
		clear(t.benchmarkRows)
	}
	t.items, t.heights = nil, nil
	t.olderRequested, t.newerRequested = false, false
	t.benchmarkAllowOlder, t.benchmarkAllowNewer = false, false
	t.setHeader(conv)
	t.showPlaceholder(false)
	t.list.Refresh()
	t.backend.OpenConversation(conv.ID)
	t.refresh(true)
}

// setHeader shows the conversation's avatar and cleaned name.
func (t *threadView) setHeader(conv domain.Conversation) {
	name := cleanLine(conv.Name)
	t.avatar.set(conv.ID, name)
	t.title.set(name, fynetheme.ColorNameForeground, true)
}

// close returns to the placeholder (the conversation went away).
func (t *threadView) close() {
	t.conv = domain.Conversation{}
	if t.benchmarkRows != nil {
		clear(t.benchmarkRows)
	}
	t.items, t.heights = nil, nil
	t.list.Refresh()
	t.showPlaceholder(true)
}

// convID is the open conversation, or "".
func (t *threadView) convID() string { return t.conv.ID }

// updateConversation refreshes the header when the open conversation changed.
func (t *threadView) updateConversation(conv domain.Conversation) {
	if conv.ID != t.conv.ID {
		return
	}
	t.conv = conv
	t.setHeader(conv)
}

// refresh re-reads the window. It keeps the reading position when older
// messages are prepended, and scrolls to the bottom on open and when a new
// message arrives at the end. Scrolling happens before the list redraws, so
// a loading row is only requested when it is really on screen.
func (t *threadView) refresh(opened bool) {
	if t.conv.ID == "" {
		return
	}
	w := t.backend.Thread(t.conv.ID)
	if t.benchmarkRows != nil {
		clear(t.benchmarkRows)
	}
	oldItems, oldHeights := t.items, t.heights
	oldOffset := t.list.GetScrollOffset()
	t.items = buildItems(w.Messages, w.HasOlder, w.HasNewer, t.conv.IsGroup)
	if !opened && sameRows(oldItems, t.items) {
		t.refreshChangedRows(oldItems)
		return
	}
	t.fullRefreshes++
	if !sameEnds(oldItems, t.items, true) {
		t.olderRequested = false
	}
	if !sameEnds(oldItems, t.items, false) {
		t.newerRequested = false
	}

	t.refreshing = true
	t.recomputeHeights()
	switch {
	case opened || len(oldItems) == 0:
		t.scrollToBottom()
	case !w.HasNewer && lastKey(t.items) != lastKey(oldItems):
		t.scrollToBottom()
	default:
		t.keepAnchor(oldItems, oldHeights, oldOffset)
	}
	t.list.Refresh()
	t.refreshing = false
	t.pageIfEndVisible()
}

// sameRows reports the same rows in the same order (same kinds and message
// keys): only statuses or texts changed, nothing moved.
func sameRows(a, b []threadItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].kind != b[i].kind || a[i].key() != b[i].key() {
			return false
		}
	}
	return true
}

// refreshChangedRows redraws only the rows that changed (a status update
// such as Sending -> Delivered). A full List.Refresh would rebind every
// visible row and drop the template pool, which costs widget churn and
// memory (QA #16).
func (t *threadView) refreshChangedRows(old []threadItem) {
	width := t.width
	if width <= 0 {
		width = bubbleMaxWidth
	}
	for i, it := range t.items {
		// Whole-struct comparison on purpose: it covers every field. Equal
		// instants with another Location or monotonic reading compare
		// unequal, which only costs a redundant RefreshItem, never a missed one.
		if it == old[i] {
			continue
		}
		t.heights[i] = rowHeight(it, width, t.measurer, t.proto)
		t.list.SetItemHeight(i, t.heights[i])
		t.list.RefreshItem(i)
	}
}

// pageIfEndVisible requests a page when a loading row is inside the
// viewport, e.g. a short first page that does not fill the pane.
func (t *threadView) pageIfEndVisible() {
	n := len(t.items)
	if n == 0 || t.list.Size().Height <= 0 {
		return
	}
	top := t.list.GetScrollOffset()
	bottom := top + t.list.Size().Height
	if t.items[0].kind == itemLoadOlder && top < t.heights[0] {
		t.requestOlder()
	}
	if t.items[n-1].kind == itemLoadNewer && bottom > offsetOf(t.heights, n-1) {
		t.requestNewer()
	}
}

func (t *threadView) requestOlder() {
	if t.benchmarkPageGate && !t.benchmarkAllowOlder {
		return
	}
	if !t.olderRequested {
		t.olderRequested = true
		t.benchmarkAllowOlder = false
		t.backend.LoadOlder(t.conv.ID)
	}
}

func (t *threadView) requestNewer() {
	if t.benchmarkPageGate && !t.benchmarkAllowNewer {
		return
	}
	if !t.newerRequested {
		t.newerRequested = true
		t.benchmarkAllowNewer = false
		t.backend.LoadNewer(t.conv.ID)
	}
}

// keepAnchor shifts the offset by how much the first old message moved.
func (t *threadView) keepAnchor(oldItems []threadItem, oldHeights []float32, oldOffset float32) {
	anchor := firstMessageIndex(oldItems)
	if anchor < 0 {
		return
	}
	key := oldItems[anchor].key()
	for i, it := range t.items {
		if it.key() == key {
			delta := offsetOf(t.heights, i) - offsetOf(oldHeights, anchor)
			if delta != 0 {
				t.list.ScrollToOffset(oldOffset + delta)
			}
			return
		}
	}
}

func (t *threadView) scrollToBottom() {
	t.list.ScrollToOffset(offsetOf(t.heights, len(t.heights)))
}

// setWidth is called when the list area is laid out at a new width.
func (t *threadView) setWidth(w float32) {
	if w == t.width {
		return
	}
	t.width = w
	t.recomputeHeights()
}

func (t *threadView) recomputeHeights() {
	width := t.width
	if width <= 0 {
		width = bubbleMaxWidth
	}
	t.heights = make([]float32, len(t.items))
	for i, it := range t.items {
		t.heights[i] = rowHeight(it, width, t.measurer, t.proto)
		t.list.SetItemHeight(i, t.heights[i])
	}
}

func (t *threadView) updateRow(id widget.ListItemID, o fyne.CanvasObject) {
	t.activity.note()
	row, ok := holderRow[*messageRow](o)
	if !ok || id >= len(t.items) {
		return
	}
	it := t.items[id]
	row.set(it, t.now())
	if t.benchmarkRows != nil {
		t.benchmarkRows[o] = id
	}
	// A loading row being drawn by a scroll means it is on screen: page in.
	if t.refreshing {
		return
	}
	switch it.kind {
	case itemLoadOlder:
		t.requestOlder()
	case itemLoadNewer:
		t.requestNewer()
	}
}

// resend retries a Failed message at once. An Unconfirmed one may already
// have reached the phone, so the user confirms the possible duplicate first.
func (t *threadView) resend(m domain.Message) {
	send := func() { t.backend.Resend(m.ConvID, m.TmpID) }
	if m.Status == domain.StatusUnconfirmed {
		t.confirm(resendTitle, resendBody, resendConfirm, send)
		return
	}
	send()
}
func (t *threadView) drop(m domain.Message) { t.backend.DeleteFailed(m.ConvID, m.TmpID) }

func firstMessageIndex(items []threadItem) int {
	for i, it := range items {
		if it.kind == itemMessage {
			return i
		}
	}
	return -1
}

func lastKey(items []threadItem) string {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].kind == itemMessage {
			return items[i].key()
		}
	}
	return ""
}

// sameEnds reports whether the first (head) or last message is unchanged.
func sameEnds(a, b []threadItem, head bool) bool {
	if head {
		ia, ib := firstMessageIndex(a), firstMessageIndex(b)
		return ia >= 0 && ib >= 0 && a[ia].key() == b[ib].key()
	}
	return lastKey(a) != "" && lastKey(a) == lastKey(b)
}

// offsetOf is the y of row i: the rows above it plus the list's padding
// after each of them.
func offsetOf(hs []float32, i int) float32 {
	var y float32
	for _, h := range hs[:i] {
		y += h + fynetheme.Padding()
	}
	return y
}

// widthWatcher fills its child and reports width changes.
type widthWatcher struct{ onWidth func(float32) }

func (w *widthWatcher) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	w.onWidth(size.Width)
	for _, o := range objects {
		o.Resize(size)
		o.Move(fyne.NewPos(0, 0))
	}
}

func (w *widthWatcher) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objects {
		s = s.Max(o.MinSize())
	}
	return s
}
