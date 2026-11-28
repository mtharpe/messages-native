package store

import (
	"cmp"
	"slices"
	"sync"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// ThreadSnapshot is a copy of one thread window, oldest message first.
type ThreadSnapshot struct {
	Messages []domain.Message
	HasOlder bool
	HasNewer bool
	Loading  bool
}

type thread struct {
	msgs     []domain.Message // oldest first
	hasOlder bool
	hasNewer bool
	loading  bool
}

// Window holds the conversation list and the thread windows.
type Window struct {
	mu      sync.Mutex
	convs   []domain.Conversation // most recent first
	threads map[string]*thread
	recent  []string // thread IDs, least recently used first
	maxMsgs int
	maxThr  int
	maxConv int
}

// New returns an empty Window with the config caps.
func New() *Window {
	return newWindow(config.WindowMaxMessages, config.WindowThreads, config.CacheMaxConversations)
}

func newWindow(maxMsgs, maxThreads, maxConvs int) *Window {
	return &Window{threads: map[string]*thread{}, maxMsgs: maxMsgs, maxThr: maxThreads, maxConv: maxConvs}
}

// Clear drops everything (logout, wipe).
func (w *Window) Clear() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.convs, w.threads, w.recent = nil, map[string]*thread{}, nil
}

// ClearThreads drops the thread windows but keeps the list.
func (w *Window) ClearThreads() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.threads, w.recent = map[string]*thread{}, nil
}

// compareMessages orders by (timestamp, ID), the order of every window.
func compareMessages(a, b domain.Message) int {
	if c := a.Timestamp.Compare(b.Timestamp); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

func sortOldestFirst(msgs []domain.Message) { slices.SortStableFunc(msgs, compareMessages) }
