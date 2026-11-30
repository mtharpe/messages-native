package ui

import (
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"messages-native/internal/app/view"
	"messages-native/internal/ui/preview"
)

// fakeTimers is a hand-driven afterFunc with a hand-driven clock.
type fakeTimers struct {
	mu      sync.Mutex
	now     time.Time
	pending []*fakeTimer
}

type fakeTimer struct {
	at      time.Time
	fn      func()
	stopped bool
}

func (t *fakeTimer) Stop() bool { t.stopped = true; return true }

func (ft *fakeTimers) clock() time.Time {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.now
}

func (ft *fakeTimers) after(d time.Duration, fn func()) stopper {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &fakeTimer{at: ft.now.Add(d), fn: fn}
	ft.pending = append(ft.pending, t)
	return t
}

// advance moves the clock by d and fires every timer due by then, in order.
func (ft *fakeTimers) advance(d time.Duration) {
	ft.mu.Lock()
	end := ft.now.Add(d)
	ft.mu.Unlock()
	for {
		ft.mu.Lock()
		var next *fakeTimer
		idx := -1
		for i, t := range ft.pending {
			if !t.stopped && !t.at.After(end) && (next == nil || t.at.Before(next.at)) {
				next, idx = t, i
			}
		}
		if next == nil {
			ft.now = end
			ft.mu.Unlock()
			return
		}
		ft.pending = append(ft.pending[:idx], ft.pending[idx+1:]...)
		ft.now = next.at
		ft.mu.Unlock()
		next.fn()
	}
}

func (ft *fakeTimers) armed() int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	n := 0
	for _, t := range ft.pending {
		if !t.stopped {
			n++
		}
	}
	return n
}

type flushProbe struct {
	timers   *fakeTimers
	flusher  *idleFlusher
	repaints int
	releases int
}

func newFlushProbe() *flushProbe {
	p := &flushProbe{timers: &fakeTimers{now: fixedNow}}
	inline := func(fn func()) { fn() }
	p.flusher = newIdleFlusher(inline, p.timers.clock, p.timers.after,
		func() { p.repaints++ }, func() { p.releases++ })
	return p
}

func TestIdleFlushRepaintsTwiceThenStops(t *testing.T) {
	p := newFlushProbe()
	p.flusher.note()
	p.timers.advance(idleFlushDelay - time.Second)
	if p.repaints != 0 {
		t.Fatalf("repainted %d times before the quiet time elapsed", p.repaints)
	}
	p.timers.advance(time.Second)
	if p.repaints != 1 || p.releases != 1 {
		t.Fatalf("after the delay: repaints %d releases %d, want 1 and 1", p.repaints, p.releases)
	}
	p.timers.advance(idleFlushPassGap)
	if p.repaints != idleFlushPasses || p.releases != idleFlushPasses {
		t.Fatalf("after the second pass: repaints %d releases %d, want %d", p.repaints, p.releases, idleFlushPasses)
	}
	p.timers.advance(time.Hour)
	if p.repaints != idleFlushPasses || p.timers.armed() != 0 {
		t.Fatalf("kept flushing while idle: repaints %d, timers armed %d", p.repaints, p.timers.armed())
	}
}

func TestIdleFlushWaitsWhileActive(t *testing.T) {
	p := newFlushProbe()
	p.flusher.note()
	for range 10 { // activity every 30 s for 5 min
		p.timers.advance(30 * time.Second)
		p.flusher.note()
	}
	if p.repaints != 0 {
		t.Fatalf("repainted %d times while the UI was active", p.repaints)
	}
	if p.timers.armed() != 1 {
		t.Fatalf("%d timers armed, want exactly 1 (note must not stack timers)", p.timers.armed())
	}
	p.timers.advance(idleFlushDelay)
	if p.repaints != 1 {
		t.Fatalf("repaints %d after going quiet, want 1", p.repaints)
	}
}

func TestIdleFlushRestartsAfterNewActivity(t *testing.T) {
	p := newFlushProbe()
	p.flusher.note()
	p.timers.advance(idleFlushDelay + idleFlushPassGap)
	p.flusher.note() // the user comes back
	p.timers.advance(idleFlushDelay + idleFlushPassGap)
	if p.repaints != 2*idleFlushPasses {
		t.Fatalf("repaints %d over two idle periods, want %d", p.repaints, 2*idleFlushPasses)
	}
}

func TestIdleFlushActivityBetweenPassesStartsOver(t *testing.T) {
	p := newFlushProbe()
	p.flusher.note()
	p.timers.advance(idleFlushDelay) // first pass
	p.timers.advance(time.Second)
	p.flusher.note()
	p.timers.advance(idleFlushPassGap) // the second pass is now a fresh wait
	if p.repaints != 1 {
		t.Fatalf("repaints %d: the second pass ran though the user came back", p.repaints)
	}
	// The fresh period's first pass is due idleFlushDelay after the note,
	// which is idleFlushDelay - idleFlushPassGap from here.
	p.timers.advance(idleFlushDelay - idleFlushPassGap)
	if p.repaints != 2 {
		t.Fatalf("repaints %d after the new quiet time, want 2", p.repaints)
	}
}

func TestIdleFlushStopCancels(t *testing.T) {
	p := newFlushProbe()
	p.flusher.note()
	p.flusher.stop()
	p.flusher.note()
	p.timers.advance(time.Hour)
	if p.repaints != 0 || p.releases != 0 {
		t.Fatalf("flushed after stop: repaints %d releases %d", p.repaints, p.releases)
	}
}

func TestIdleFlushFollowsFyneCacheEnv(t *testing.T) {
	if got := fyneCacheLifetime(""); got != defaultFyneCacheLifetime {
		t.Fatalf("unset: %v, want %v", got, defaultFyneCacheLifetime)
	}
	if got := fyneCacheLifetime("5m"); got != 5*time.Minute {
		t.Fatalf("FYNE_CACHE=5m: %v", got)
	}
	if got := fyneCacheLifetime("junk"); got != defaultFyneCacheLifetime {
		t.Fatalf("invalid value: %v, want the default", got)
	}
}

func TestIdleFlushNilIsSafe(t *testing.T) {
	var f *idleFlusher
	f.note()
	f.stop()
	var a activitySink
	a.note()
}

// touchSpy is a backend with the Controller's optional Touch.
type touchSpy struct {
	*spyBackend
	mu      sync.Mutex
	touches int
}

func (b *touchSpy) Touch() {
	b.mu.Lock()
	b.touches++
	b.mu.Unlock()
}

func TestIdleFlushCallsTouchWhenOffered(t *testing.T) {
	newThemedApp(t)
	b := &touchSpy{spyBackend: &spyBackend{Backend: preview.New(preview.Options{})}}
	t.Cleanup(func() { _ = b.Close() })
	s := newShell(b, func(fn func()) { fn() }, func() time.Time { return fixedNow })
	w := test.NewTempWindow(t, nil)
	s.attach(w)
	s.startIdleFlush(w)
	t.Cleanup(s.close)
	if s.idle.release == nil {
		t.Fatal("a backend with Touch got no release hook")
	}
	s.idle.release()
	if b.touches != 1 {
		t.Fatalf("touches %d, want 1", b.touches)
	}

	plain := newShell(&spyBackend{Backend: preview.New(preview.Options{})}, func(fn func()) { fn() }, time.Now)
	plain.startIdleFlush(w)
	t.Cleanup(plain.close)
	if plain.idle.release != nil {
		t.Fatal("a backend without Touch got a release hook")
	}
}

// The panes report scrolling and typing, and the shell reports backend
// changes, so a session in use never gets a flush repaint.
func TestActivityReachesTheFlusher(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	var notes int
	h.shell.main.setActivity(func() { notes++ })

	tv.list.Refresh() // binds the visible rows, as scrolling does
	if notes == 0 {
		t.Fatal("binding thread rows reported no activity")
	}
	notes = 0
	h.shell.main.list.list.Refresh()
	if notes == 0 {
		t.Fatal("binding conversation rows reported no activity")
	}
	notes = 0
	test.Type(h.shell.main.composer.entry, "hi")
	if notes == 0 {
		t.Fatal("typing reported no activity")
	}

	p := newFlushProbe()
	h.shell.idle = p.flusher
	h.shell.handle(view.Change{Kind: view.ConversationsChanged})
	if p.timers.armed() != 1 {
		t.Fatal("a backend change did not start an idle period")
	}
}

// Touch must not come back as a backend change: that would re-arm the
// flush forever (go-core-engineer confirmed the Controller never does).
func TestRepaintDoesNotReportActivity(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.openFirst()
	var notes int
	h.shell.main.setActivity(func() { notes++ })
	repaintWindow(h.window)
	h.queue.drain()
	if notes != 0 {
		t.Fatalf("the flush repaint reported %d activities: it would re-arm itself", notes)
	}
}
