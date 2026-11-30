package app

import (
	"time"

	"messages-native/internal/config"
)

// Idle memory release (#25). An idle app never triggers a GC, so the Go heap
// stays resident at its growth target, and glibc keeps the freed C heap of
// the GL driver. Once nothing has happened for config.IdleReleaseAfter, the
// Controller hands that memory back to the OS, once per idle period: it
// costs one GC, which is nothing next to a user's pause.
//
// Activity is every change the UI is told about (notify) plus Touch, which
// the UI may call from key and scroll handlers so a release never lands
// while the user is typing a long message.

// Touch records UI activity that does not go through the Controller
// (typing, scrolling an already loaded window). Cheap; safe from any goroutine.
func (c *Controller) Touch() { c.touch() }

func (c *Controller) touch() {
	now := c.deps.Now()
	c.idleMu.Lock()
	c.activeAt, c.released = now, false
	c.idleMu.Unlock()
}

func (c *Controller) idleReleaseLoop() {
	tick := time.NewTicker(config.IdleReleaseCheck)
	defer tick.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-tick.C:
			c.releaseIfIdle()
		}
	}
}

// releaseIfIdle releases memory when idle long enough and not yet released
// in this idle period. The check and the mark are one critical section, so
// an activity cannot slip between them and cost the next period its release.
func (c *Controller) releaseIfIdle() {
	now := c.deps.Now()
	c.idleMu.Lock()
	due := !c.released && now.Sub(c.activeAt) >= config.IdleReleaseAfter
	if due {
		c.released = true
	}
	c.idleMu.Unlock()
	if due {
		c.deps.ReleaseMemory()
	}
}
