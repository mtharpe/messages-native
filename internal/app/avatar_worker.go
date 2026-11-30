package app

import (
	"context"
	"errors"
	"time"

	"messages-native/internal/avatar"
	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// avatarJob is what one piece of work is bound to: the photo generation and
// the store, both taken under av.mu when the work is popped. Results are
// written to that store only, never to whatever c.cache() is later: a wipe
// bumps the generation first, then closes the old store, so a late write is
// either refused by the generation check or lands in a store being wiped.
type avatarJob struct {
	gen   uint64
	store cache.Store
}

// avatarWorker drains the wants: cache lookups first (cheap and local), then
// phone batches while they are allowed. One worker at a time (av.running),
// so one decode and one phone request at a time.
func (c *Controller) avatarWorker() {
	a := c.av
	for {
		a.mu.Lock()
		if c.ctx.Err() != nil {
			a.running = false
			a.mu.Unlock()
			return
		}
		job := avatarJob{gen: a.generation, store: c.cache()} // lock order: av.mu, then mu
		if len(a.local) > 0 {
			w := popNewest(&a.local, 1)[0]
			a.mu.Unlock()
			c.loadCachedAvatar(w, job)
			continue
		}
		if len(a.phone) > 0 && c.phoneBatchAllowedLocked() {
			batch := popNewest(&a.phone, config.AvatarBatchSize)
			a.mu.Unlock()
			if c.fetchAvatars(batch, job) {
				continue
			}
			a.mu.Lock() // failed: wait for a kick (Ready, cooldown end, a miss)
			a.running = false
			a.mu.Unlock()
			return
		}
		a.running = false // the next Avatar miss or kick restarts it
		a.mu.Unlock()
		return
	}
}

// phoneBatchAllowedLocked: Ready, painted, no outbox drain running or queued
// on the lane, out of cooldown, and a Messenger with the thumbnail port
// (§13.1). The lane's own kick (queued behind the drain) runs with the lane
// still marked running, so the test is on the queue, not on laneRunning.
func (c *Controller) phoneBatchAllowedLocked() bool {
	if !c.av.painted || c.deps.Now().Before(c.av.cooldownUntil) {
		return false
	}
	if _, ok := c.thumbnails(); !ok {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status.State == domain.StateReady && !c.draining && len(c.lane) == 0
}

// loadCachedAvatar shows a cached photo, and queues the participant for the
// phone when there is none or it is stale (§13.4 refresh).
func (c *Controller) loadCachedAvatar(w avatarWant, job avatarJob) {
	a := c.av
	if c.inLRU(w.participantID) {
		return
	}
	now := c.deps.Now()
	rec, found, err := job.store.Avatar(w.participantID)
	if err != nil || !found {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.generation != job.gen {
			return
		}
		at, asked := a.answered[w.participantID]
		if !asked || stale(at, now) {
			a.phone = pushWant(a.phone, w)
		}
		return
	}
	var shown bool
	if len(rec.JPEG) > 0 {
		shown = c.showAvatar(w, rec.JPEG, rec.FetchedAt, job.gen)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.generation != job.gen {
		return
	}
	if !shown {
		a.noPhoto[w.participantID] = rec.FetchedAt
	}
	if stale(rec.FetchedAt, now) {
		a.phone = pushWant(a.phone, w) // shown as it is meanwhile
	}
}

// stale: older than AvatarRefreshAfter, or dated in the future (a clock
// change), so a wrong date cannot freeze a photo forever.
func stale(at, now time.Time) bool {
	return at.After(now) || now.Sub(at) >= config.AvatarRefreshAfter
}

func (c *Controller) inLRU(pid string) bool {
	c.av.mu.Lock()
	defer c.av.mu.Unlock()
	return c.av.lru.has(pid)
}

// showAvatar decodes our own thumbnail into the LRU and tells the UI.
func (c *Controller) showAvatar(w avatarWant, jpeg []byte, fetchedAt time.Time, gen uint64) bool {
	img, err := avatar.Decode(jpeg)
	if err != nil {
		return false
	}
	a := c.av
	a.mu.Lock()
	if a.generation != gen {
		a.mu.Unlock()
		return false
	}
	a.lru.put(w.participantID, img, fetchedAt, c.deps.Now())
	delete(a.noPhoto, w.participantID)
	a.mu.Unlock()
	c.notify(avatarChanged(w.convID))
	return true
}

// fetchAvatars asks the phone for one batch and stores every answer, photo
// or "no photo". Only the requested IDs are read from the answer (R-IN-5):
// gmclient filters already, this does not rely on it. It reports success.
func (c *Controller) fetchAvatars(batch []avatarWant, job avatarJob) bool {
	t, ok := c.thumbnails()
	if !ok {
		return false
	}
	ids := make([]string, len(batch))
	for i, w := range batch {
		ids[i] = w.participantID
	}
	ctx, cancel := c.requestCtx(config.RequestTimeout)
	answer, err := t.ParticipantThumbnails(ctx, ids)
	cancel()
	if err != nil {
		c.avatarBatchFailed(batch, job.gen, err)
		return false
	}
	now := c.deps.Now()
	for _, w := range batch {
		raw := answer[w.participantID]
		var jpeg []byte
		if len(raw) > 0 {
			out, perr := avatar.Process(raw)
			clear(raw)
			if perr != nil {
				c.countRejection()
			} else {
				jpeg = out
			}
		}
		c.storeAnswer(w, jpeg, now, job)
	}
	return true
}

// storeAnswer caches one answer and updates the LRU. An empty answer for a
// participant who had a photo replaces it with "no photo" (§13.4).
func (c *Controller) storeAnswer(w avatarWant, jpeg []byte, at time.Time, job avatarJob) {
	gen := job.gen
	a := c.av
	a.mu.Lock()
	current := a.generation == gen
	if current {
		a.answered[w.participantID] = at
	}
	a.mu.Unlock()
	if !current {
		return
	}
	if c.beforeAvatarPut != nil {
		c.beforeAvatarPut() // test seam: a wipe between the check and the write
	}
	_ = job.store.PutAvatar(w.participantID, jpeg, at) // the job's store only; memory mode: no-op
	if len(jpeg) > 0 && c.showAvatar(w, jpeg, at, gen) {
		return
	}
	a.mu.Lock()
	if a.generation != gen {
		a.mu.Unlock()
		return
	}
	a.noPhoto[w.participantID] = at
	hadPhoto := a.lru.remove(w.participantID)
	a.mu.Unlock()
	if hadPhoto {
		c.notify(avatarChanged(w.convID))
	}
}

func (c *Controller) countRejection() {
	c.av.mu.Lock()
	c.av.rejected++
	c.av.mu.Unlock()
}

// avatarBatchFailed puts the batch back unless the request itself was wrong.
// A phone that did not answer starts the cooldown; a lost connection or a
// cancel waits for the next Ready, without one.
func (c *Controller) avatarBatchFailed(batch []avatarWant, gen uint64, err error) {
	a := c.av
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.generation != gen {
		return
	}
	if errors.Is(err, domain.ErrInvalidArgument) {
		// The port refused the request itself (more than AvatarBatchSize IDs
		// or an empty ID, which this worker never sends). Asking again would
		// fail the same way on every bind: "no photo" for this session, until
		// AvatarRefreshAfter like any answer.
		now := c.deps.Now()
		for _, w := range batch {
			a.noPhoto[w.participantID] = now
			a.answered[w.participantID] = now
		}
		return
	}
	for _, w := range batch {
		a.phone = pushWant(a.phone, w) // back in its place by recency
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, domain.ErrNotConnected),
		errors.Is(err, domain.ErrNotPaired), errors.Is(err, domain.ErrClosed):
		// nothing to do with the phone: the next Ready kicks the worker
	default: // not responding, or an answer we could not use: back off
		a.cooldownUntil = c.deps.Now().Add(config.AvatarCooldown)
		// The wake-up runs on the real clock, the check above on deps.Now:
		// with a test clock ahead of real time, the next Avatar miss is what
		// restarts the worker (it re-checks cooldownUntil then).
		time.AfterFunc(config.AvatarCooldown, c.kickAvatars)
	}
}
