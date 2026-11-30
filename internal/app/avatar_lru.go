package app

import (
	"container/list"
	"image"
	"time"

	"messages-native/internal/config"
)

// avatarLRU keeps the most recently shown decoded thumbnails, by participant
// ID (docs/architecture.md §13.5): config.AvatarLRUSize entries of 120² RGBA,
// about 1.8 MB. An entry read within config.AvatarInUseFor is in use (its cell
// is bound right now) and is not evicted, so more bound cells than the size
// reach a fixed point instead of evicting, reloading and re-binding each
// other forever; the LRU then holds up to config.AvatarLRUHardCap entries
// until those reads age, and shrinks back on the next insert.
// Not safe for concurrent use: avatarState.mu guards it.
type avatarLRU struct {
	size, hardCap int
	order         *list.List // front: most recent; values are *lruEntry
	byID          map[string]*list.Element
}

type lruEntry struct {
	id        string
	img       image.Image
	fetchedAt time.Time // when the phone sent it, for the refresh
	readAt    time.Time // last get or put
}

func newAvatarLRU(size int) *avatarLRU {
	return &avatarLRU{size: size, hardCap: config.AvatarLRUHardCap, order: list.New(), byID: map[string]*list.Element{}}
}

// get returns the thumbnail (nil when absent) and when it was fetched.
func (l *avatarLRU) get(id string, now time.Time) (image.Image, time.Time) {
	e, ok := l.byID[id]
	if !ok {
		return nil, time.Time{}
	}
	l.order.MoveToFront(e)
	entry := e.Value.(*lruEntry)
	entry.readAt = now
	return entry.img, entry.fetchedAt
}

func (l *avatarLRU) put(id string, img image.Image, fetchedAt, now time.Time) {
	if e, ok := l.byID[id]; ok {
		entry := e.Value.(*lruEntry)
		entry.img, entry.fetchedAt, entry.readAt = img, fetchedAt, now
		l.order.MoveToFront(e)
		return
	}
	l.byID[id] = l.order.PushFront(&lruEntry{id: id, img: img, fetchedAt: fetchedAt, readAt: now})
	l.shrink(now)
}

// shrink evicts from the back down to size, skipping entries in use, and
// below the hard cap whatever their use.
func (l *avatarLRU) shrink(now time.Time) {
	for e := l.order.Back(); e != nil && l.order.Len() > l.size; {
		prev := e.Prev()
		entry := e.Value.(*lruEntry)
		if now.Sub(entry.readAt) >= config.AvatarInUseFor || l.order.Len() > l.hardCap {
			l.order.Remove(e)
			delete(l.byID, entry.id)
		}
		e = prev
	}
}

// has reports id without counting as a read (the worker's own check).
func (l *avatarLRU) has(id string) bool {
	_, ok := l.byID[id]
	return ok
}

// remove drops id and reports whether it was there.
func (l *avatarLRU) remove(id string) bool {
	e, ok := l.byID[id]
	if ok {
		l.order.Remove(e)
		delete(l.byID, id)
	}
	return ok
}

func (l *avatarLRU) len() int { return l.order.Len() }
