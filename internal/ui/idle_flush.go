package ui

import (
	"os"
	"sync"
	"time"
)

// Fyne 2.8.3 frees expired glyph textures and widget renderers only while it
// paints a frame (glfw/loop.go repaintWindow → FreeDirtyTextures, and
// cache.Clean destroys renderers only when the canvas refreshed). An idle
// window paints nothing, so everything a session scrolled through stays
// allocated however long it sits idle (#25: idle = loaded on a real GPU).
// idleFlusher fixes that from outside Fyne: once the UI has been quiet past
// Fyne's cache lifetime it asks for one repaint, then one more, and stops
// until the next activity.
const (
	// defaultFyneCacheLifetime is Fyne's internal cache.ValidDuration (not
	// exported): a cache entry unused for this long is expired.
	defaultFyneCacheLifetime = time.Minute
	// fyneCacheEnv overrides that lifetime; Fyne reads it the same way.
	fyneCacheEnv = "FYNE_CACHE"
	// idleFlushMargin lets entries touched by the last frame expire too.
	idleFlushMargin = 15 * time.Second
	// idleFlushPassGap separates the passes: the second frees what the
	// first left once it destroyed the expired renderers.
	idleFlushPassGap = 15 * time.Second
	// idleFlushPasses is how many repaints one idle period gets.
	idleFlushPasses = 2
)

// idleFlushDelay is the quiet time before the first flush repaint: Fyne's
// cache lifetime plus a margin. It follows FYNE_CACHE like Fyne does, or a
// larger lifetime would make the flush fire before anything expired.
var idleFlushDelay = fyneCacheLifetime(os.Getenv(fyneCacheEnv)) + idleFlushMargin

// fyneCacheLifetime mirrors fyne internal/cache/base.go init.
func fyneCacheLifetime(env string) time.Duration {
	if d, err := time.ParseDuration(env); err == nil {
		return d
	}
	return defaultFyneCacheLifetime
}

// activitySink is told about UI activity Fyne gives no global hook for
// (rows bound while scrolling, typing). A nil sink ignores it.
type activitySink func()

func (a activitySink) note() {
	if a != nil {
		a()
	}
}

// stopper is the part of *time.Timer the flusher uses.
type stopper interface{ Stop() bool }

// afterFunc is time.AfterFunc, injectable for tests.
type afterFunc func(d time.Duration, f func()) stopper

func realAfterFunc(d time.Duration, f func()) stopper { return time.AfterFunc(d, f) }

// idleFlusher repaints the window after the UI goes quiet. note is cheap and
// safe from any goroutine; while a timer is armed it only records the time.
type idleFlusher struct {
	run     runner
	now     func() time.Time
	after   afterFunc
	repaint func() // runs on the UI goroutine
	release func() // asks for a memory release after the repaint; may be nil

	mu         sync.Mutex
	lastActive time.Time
	passes     int // repaints done in the current idle period
	timer      stopper
	stopped    bool
}

func newIdleFlusher(run runner, now func() time.Time, after afterFunc, repaint, release func()) *idleFlusher {
	return &idleFlusher{run: run, now: now, after: after, repaint: repaint, release: release}
}

// note records activity and starts a new idle period.
// A nil flusher (tests, before the window shows) ignores it.
func (f *idleFlusher) note() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped {
		return
	}
	f.lastActive = f.now()
	f.passes = 0
	if f.timer == nil {
		f.timer = f.after(idleFlushDelay, f.fire)
	}
}

// stop cancels any pending repaint for good (the window closed).
func (f *idleFlusher) stop() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
}

// fire runs on the timer goroutine: re-arms if activity came since, or
// repaints and arms the next pass.
func (f *idleFlusher) fire() {
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		return
	}
	// note resets passes, so a first pass means activity may have come
	// since the timer was armed: wait out the rest of the quiet time.
	if quiet := f.now().Sub(f.lastActive); f.passes == 0 && quiet < idleFlushDelay {
		f.timer = f.after(idleFlushDelay-quiet, f.fire)
		f.mu.Unlock()
		return
	}
	f.passes++
	if f.passes < idleFlushPasses {
		f.timer = f.after(idleFlushPassGap, f.fire)
	} else {
		f.timer = nil
	}
	f.mu.Unlock()

	f.run(f.repaint)
	if f.release != nil {
		f.release()
	}
}
