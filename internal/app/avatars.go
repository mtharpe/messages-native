package app

import (
	"cmp"
	"image"
	"slices"
	"sync"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Contact photos (docs/architecture.md §13.5). Avatar is called by the UI
// while binding a visible cell; it only reads the LRU and, on a miss, queues
// the participant for the avatar worker. The worker, one goroutine at most,
// unseals the cached record and decodes it (internal/avatar, one decode at a
// time), and asks the phone, in batches, only for what is missing or stale,
// only when Ready, after the first paint, behind the outbox lane, and not
// during the cooldown that follows a phone that did not answer. It never logs:
// rejected photos are only counted.

// avatarWant is one participant whose photo a visible cell asked for.
type avatarWant struct {
	participantID string
	convID        string // for AvatarChanged
	seq           uint64 // order of the Avatar call: higher is more recent
}

type avatarState struct {
	mu  sync.Mutex
	lru *avatarLRU
	// noPhoto: the cache or the phone said "no photo" (or sent a photo we
	// refused), and when: initials without asking again on every bind,
	// until it is stale like any record (§13.4).
	noPhoto map[string]time.Time
	// answered: when the phone last answered for a participant this session,
	// so memory mode (which caches nothing) does not ask again for a photo
	// the LRU dropped.
	answered map[string]time.Time
	// local waits for a cache lookup, phone for a phone batch; both newest
	// last, deduplicated and bounded by config.AvatarLRUSize: a want pushed
	// out by that many newer ones belongs to a cell that scrolled away, and
	// is asked again if the cell comes back.
	local, phone  []avatarWant
	running       bool
	cooldownUntil time.Time
	painted       bool // the first paint is done (set with maintenance)
	// generation changes with every wipe: a worker result from before the
	// wipe is dropped, never written to the new cache.
	generation uint64
	rejected   int    // photos the phone sent that avatar.Process refused
	nextSeq    uint64 // for avatarWant.seq
}

func newAvatarState() *avatarState {
	return &avatarState{lru: newAvatarLRU(config.AvatarLRUSize), noPhoto: map[string]time.Time{}, answered: map[string]time.Time{}}
}

// Avatar implements view.Backend. It never blocks, decodes or does I/O. The
// backend decides who has a photo, never the UI: unpaired, groups, ourselves,
// non-contacts and unknown IDs are nil and queue nothing.
func (c *Controller) Avatar(convID string) image.Image {
	if !c.isPaired() {
		return nil
	}
	conv, ok := c.window.Conversation(convID)
	if !ok {
		return nil
	}
	pid, ok := photoParticipant(conv)
	if !ok {
		return nil
	}
	a := c.av
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextSeq++
	w := avatarWant{participantID: pid, convID: convID, seq: a.nextSeq}
	now := c.deps.Now()
	if img, fetchedAt := a.lru.get(pid, now); img != nil {
		if stale(fetchedAt, now) { // shown as it is, asked again (§13.4)
			a.phone = pushWant(a.phone, w)
			c.startAvatarWorkerLocked()
		}
		return img
	}
	if at, ok := a.noPhoto[pid]; ok {
		if stale(at, now) {
			a.phone = pushWant(a.phone, w)
			c.startAvatarWorkerLocked()
		}
		return nil
	}
	a.local = pushWant(a.local, w)
	c.startAvatarWorkerLocked()
	return nil
}

// photoParticipant is the one participant whose photo a conversation shows:
// in a 1:1 conversation, the other person, if the phone knows them as a
// contact. Groups and non-contacts have none (§13.1).
func photoParticipant(conv domain.Conversation) (string, bool) {
	if conv.IsGroup {
		return "", false
	}
	var other *domain.Participant
	for i := range conv.Participants {
		if conv.Participants[i].IsMe {
			continue
		}
		if other != nil {
			return "", false // more than one other person: a group
		}
		other = &conv.Participants[i]
	}
	if other == nil || other.ID == "" || !hasContact(*other) {
		return "", false
	}
	return other.ID, true
}

// pushWant dedupes by participant: if two 1:1 conversations share one (an SMS
// and an RCS thread with the same person), only the newest convID gets
// AvatarChanged; the other row picks the photo up on its next bind.
//
// pushWant adds w, keeping the queue ordered by recency of the Avatar call
// (oldest first) whatever order the worker moves wants in, replaces an older
// want for the same participant, and drops the oldest beyond the bound.
func pushWant(q []avatarWant, w avatarWant) []avatarWant {
	if i := slices.IndexFunc(q, func(x avatarWant) bool { return x.participantID == w.participantID }); i >= 0 {
		if q[i].seq >= w.seq {
			return q // a newer want is already queued
		}
		q = slices.Delete(q, i, i+1)
	}
	at, _ := slices.BinarySearchFunc(q, w.seq, func(x avatarWant, seq uint64) int { return cmp.Compare(x.seq, seq) })
	q = slices.Insert(q, at, w)
	if over := len(q) - config.AvatarLRUSize; over > 0 {
		q = slices.Delete(q, 0, over)
	}
	return q
}

// popNewest removes and returns up to n of the newest wants.
func popNewest(q *[]avatarWant, n int) []avatarWant {
	from := max(0, len(*q)-n)
	out := slices.Clone((*q)[from:])
	*q = (*q)[:from]
	return out
}

// kickAvatars restarts the worker if wants are waiting: after the first
// paint, behind an outbox drain, after Ready and at the end of a cooldown.
func (c *Controller) kickAvatars() {
	c.av.mu.Lock()
	defer c.av.mu.Unlock()
	if len(c.av.local) > 0 || len(c.av.phone) > 0 {
		c.startAvatarWorkerLocked()
	}
}

func (c *Controller) startAvatarWorkerLocked() {
	if c.av.running {
		return
	}
	c.av.running = true
	c.goWork(c.avatarWorker)
	// goWork refuses once Close started: then nothing runs, and nothing must.
}

// markPainted is called once the first paint is done (with maintenance).
func (c *Controller) markPainted() {
	c.av.mu.Lock()
	c.av.painted = true
	c.av.mu.Unlock()
	c.kickAvatars()
}

// resetAvatars forgets every photo: they belong to the cache that was wiped.
func (c *Controller) resetAvatars() {
	a := c.av
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation++
	a.lru = newAvatarLRU(config.AvatarLRUSize)
	a.noPhoto, a.answered = map[string]time.Time{}, map[string]time.Time{}
	a.local, a.phone = nil, nil
	a.cooldownUntil = time.Time{}
}

// AvatarRejections counts the photos the phone sent that were refused
// (format, size, dimensions, decode). A count only, never content (R-LG).
func (c *Controller) AvatarRejections() int {
	c.av.mu.Lock()
	defer c.av.mu.Unlock()
	return c.av.rejected
}

func avatarChanged(convID string) view.Change {
	return view.Change{Kind: view.AvatarChanged, ConvID: convID}
}
