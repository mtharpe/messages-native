package preview

import (
	"context"
	"sort"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// window is the part of history[convID] exposed to the view: [lo, hi).
type window struct{ lo, hi int }

// Thread implements view.Backend.
func (b *Backend) Thread(convID string) view.ThreadWindow {
	b.mu.Lock()
	defer b.mu.Unlock()
	w, ok := b.windows[convID]
	if !ok {
		return view.ThreadWindow{}
	}
	all := b.history[convID]
	return view.ThreadWindow{
		Messages: append([]domain.Message(nil), all[w.lo:w.hi]...),
		HasOlder: w.lo > 0,
		HasNewer: w.hi < len(all),
	}
}

// OpenConversation implements view.Backend.
func (b *Backend) OpenConversation(convID string) {
	b.mu.Lock()
	all := b.history[convID]
	b.windows[convID] = &window{lo: max(len(all)-pageSize, 0), hi: len(all)}
	for i := range b.convs {
		if b.convs[i].ID == convID {
			b.convs[i].Unread = false
		}
	}
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ThreadChanged, ConvID: convID}, view.Change{Kind: view.ConversationsChanged})
	b.goRun(func(ctx context.Context) { b.fetchNewest(ctx, convID) })
}

// LoadOlder implements view.Backend.
func (b *Backend) LoadOlder(convID string) {
	b.moveWindow(convID, func(w *window, _ int) {
		w.lo = max(w.lo-pageSize, 0)
		w.hi = min(w.hi, w.lo+windowCap)
	})
}

// LoadNewer implements view.Backend.
func (b *Backend) LoadNewer(convID string) {
	b.moveWindow(convID, func(w *window, n int) {
		w.hi = min(w.hi+pageSize, n)
		w.lo = max(w.lo, w.hi-windowCap)
	})
}

func (b *Backend) moveWindow(convID string, move func(w *window, n int)) {
	b.mu.Lock()
	w, ok := b.windows[convID]
	if ok {
		move(w, len(b.history[convID]))
	}
	b.mu.Unlock()
	if ok {
		b.notify(view.Change{Kind: view.ThreadChanged, ConvID: convID})
	}
}

// fetchNewest merges the newest page from the fake, plus synthetic history
// the first time, so long threads can be paged.
func (b *Backend) fetchNewest(ctx context.Context, convID string) {
	msgs, err := b.fake.FetchMessages(ctx, convID, nil, pageSize)
	if err != nil {
		return
	}
	b.mu.Lock()
	if len(b.history[convID]) == 0 && len(msgs) > 0 {
		b.history[convID] = syntheticHistory(convID, b.opts.HistoryPerConv, msgs[0].Timestamp)
	}
	for _, m := range msgs {
		b.upsertMessageLocked(m)
	}
	if w, ok := b.windows[convID]; ok && w.hi == 0 {
		n := len(b.history[convID])
		w.lo, w.hi = max(n-pageSize, 0), n
	}
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ThreadChanged, ConvID: convID})
}

// upsertMessageLocked inserts or updates by ID, or by TmpID for our echo.
// A message landing after the window's end extends the window when the
// window is at the newest message, and the window stays under windowCap.
func (b *Backend) upsertMessageLocked(m domain.Message) {
	all := b.history[m.ConvID]
	for i := range all {
		if (m.ID != "" && all[i].ID == m.ID) || (m.TmpID != "" && all[i].TmpID == m.TmpID) {
			all[i] = m
			return
		}
	}
	w := b.windows[m.ConvID]
	atEnd := w != nil && w.hi == len(all)
	all = append(all, m)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Timestamp.Before(all[j].Timestamp) })
	b.history[m.ConvID] = all
	if atEnd {
		w.hi = len(all)
		w.lo = max(w.lo, w.hi-windowCap)
	}
}

func (b *Backend) updateStatusLocked(e domain.MessageStatusChanged) {
	all := b.history[e.ConvID]
	for i := range all {
		if (e.TmpID != "" && all[i].TmpID == e.TmpID) || (e.MessageID != "" && all[i].ID == e.MessageID) {
			all[i].Status = e.Status
			if e.MessageID != "" {
				all[i].ID = e.MessageID
			}
			return
		}
	}
}

// removeLocked deletes the first message matching and fixes the window.
func (b *Backend) removeLocked(convID string, match func(domain.Message) bool) {
	all := b.history[convID]
	for i := range all {
		if !match(all[i]) {
			continue
		}
		b.history[convID] = append(all[:i:i], all[i+1:]...)
		if w := b.windows[convID]; w != nil {
			if i < w.lo {
				w.lo--
			}
			if i < w.hi {
				w.hi--
			}
		}
		return
	}
}
