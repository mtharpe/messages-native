package app

import (
	"sync/atomic"
	"testing"
	"time"

	"messages-native/internal/config"
)

// #25: memory is released once per idle period, never during activity.
func TestIdleReleaseOncePerIdlePeriod(t *testing.T) {
	var now atomic.Int64
	now.Store(time.Now().UnixNano())
	var releases atomic.Int32
	c := New(Deps{
		Now:           func() time.Time { return time.Unix(0, now.Load()) },
		ReleaseMemory: func() { releases.Add(1) },
	})
	advance := func(d time.Duration) { now.Add(int64(d)) }

	c.touch()
	advance(config.IdleReleaseAfter / 2)
	c.releaseIfIdle()
	if releases.Load() != 0 {
		t.Fatal("released while still active")
	}
	advance(config.IdleReleaseAfter)
	c.releaseIfIdle()
	c.releaseIfIdle() // same idle period: no second release
	if releases.Load() != 1 {
		t.Fatalf("%d releases in one idle period, want 1", releases.Load())
	}
	c.notify(statusChanged) // activity starts a new period
	advance(config.IdleReleaseAfter + time.Second)
	c.releaseIfIdle()
	if releases.Load() != 2 {
		t.Fatalf("%d releases after a second idle period, want 2", releases.Load())
	}
	c.Touch() // UI-only activity (typing) also defers the release
	advance(config.IdleReleaseAfter / 2)
	c.releaseIfIdle()
	if releases.Load() != 2 {
		t.Fatal("released while the user was typing")
	}
}

// Review L3: no release during the first paint (activity starts at New).
func TestNoReleaseRightAfterStart(t *testing.T) {
	var releases atomic.Int32
	c := New(Deps{ReleaseMemory: func() { releases.Add(1) }})
	c.releaseIfIdle()
	if releases.Load() != 0 {
		t.Fatal("released at startup")
	}
}

// Review nit: the start of the activity clock uses the injected clock, so a
// test clock far from the real time behaves like the real one.
func TestIdleClockStartsOnInjectedClock(t *testing.T) {
	far := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	var now atomic.Int64
	now.Store(far.UnixNano())
	var releases atomic.Int32
	c := New(Deps{
		Now:           func() time.Time { return time.Unix(0, now.Load()) },
		ReleaseMemory: func() { releases.Add(1) },
	})
	c.releaseIfIdle()
	if releases.Load() != 0 {
		t.Fatal("released at once with an injected clock")
	}
	now.Add(int64(config.IdleReleaseAfter + time.Second))
	c.releaseIfIdle()
	if releases.Load() != 1 {
		t.Fatal("never released after idling on the injected clock")
	}
}
