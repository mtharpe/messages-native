package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

const avatarMeID = "av-me"

// phonePhoto is a valid JPEG as the phone would send it (untrusted bytes).
func phonePhoto(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 160))
	for y := range 160 {
		for x := range 200 {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 0x80, A: 0xFF})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func avConvID(i int) string { return fmt.Sprintf("av-c%02d", i) }
func avPID(i int) string    { return fmt.Sprintf("av-p%02d", i) }

func oneToOne(i int) domain.Conversation {
	return domain.Conversation{
		ID:           avConvID(i),
		LastActivity: time.Now().Add(-time.Duration(i) * time.Minute),
		Participants: []domain.Participant{{ID: avatarMeID, IsMe: true}, {ID: avPID(i), Name: "Contact", HasContact: true}},
	}
}

// addConversations puts conversations in the cache (so maintenance keeps
// their photos) and in the window (so Avatar finds them).
func addConversations(t *testing.T, c *Controller, convs ...domain.Conversation) {
	t.Helper()
	if err := c.cache().UpsertConversations(convs); err != nil {
		t.Fatal(err)
	}
	c.window.UpsertConversations(convs)
}

// avatarChanges records the AvatarChanged notifications per conversation.
type avatarChanges struct {
	mu sync.Mutex
	n  map[string]int
}

func watchAvatars(c *Controller) *avatarChanges {
	w := &avatarChanges{n: map[string]int{}}
	c.Subscribe(func(ch view.Change) {
		if ch.Kind == view.AvatarChanged {
			w.mu.Lock()
			w.n[ch.ConvID]++
			w.mu.Unlock()
		}
	})
	return w
}

func (w *avatarChanges) count(convID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n[convID]
}

func readyWithPhotos(t *testing.T) (*harness, *Controller) {
	t.Helper()
	h := newHarness(t)
	c := h.start()
	h.pair()
	c.markPainted() // in production, maintenance does it after the first paint
	return h, c
}

func answerAll(photo []byte) thumbsFunc {
	return func(_ context.Context, ids []string) (map[string][]byte, error) {
		out := map[string][]byte{}
		for _, id := range ids {
			out[id] = bytes.Clone(photo)
		}
		return out, nil
	}
}

func workerIdle(c *Controller) bool {
	c.av.mu.Lock()
	defer c.av.mu.Unlock()
	return !c.av.running
}

func TestAvatarFromPhoneIsShownCachedAndReused(t *testing.T) {
	h, c := readyWithPhotos(t)
	changes := watchAvatars(c)
	addConversations(t, c, oneToOne(0))
	raw := phonePhoto(t)
	h.spy.answerThumbs(answerAll(raw))

	if img := c.Avatar(avConvID(0)); img != nil {
		t.Fatal("Avatar returned a photo before any was loaded")
	}
	eventually(t, "the photo shows", func() bool { return c.Avatar(avConvID(0)) != nil })
	img := c.Avatar(avConvID(0))
	if b := img.Bounds(); b.Dx() != config.AvatarSide || b.Dy() != config.AvatarSide {
		t.Fatalf("thumbnail is %v, want %d px square", b, config.AvatarSide)
	}
	if changes.count(avConvID(0)) == 0 {
		t.Fatal("no AvatarChanged for the conversation")
	}
	rec, ok, err := c.cache().Avatar(avPID(0))
	if err != nil || !ok || len(rec.JPEG) == 0 || len(rec.JPEG) > config.AvatarMaxStoredBytes || bytes.Equal(rec.JPEG, raw) {
		t.Fatalf("cached record = %d bytes, %v, %v; want our re-encoded thumbnail", len(rec.JPEG), ok, err)
	}

	h.stop()
	c2 := h.start() // not painted: the phone may not be asked, the cache serves
	eventually(t, "the cached photo shows after a restart", func() bool { return c2.Avatar(avConvID(0)) != nil })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 0 {
		t.Fatalf("the phone was asked %d times for a cached, fresh photo", len(calls))
	}
}

func TestGroupsNonOneToOneAndUnknownConversationsShowInitials(t *testing.T) {
	_, c := readyWithPhotos(t)
	// Contacts all, so only the group rule keeps their initials.
	group := domain.Conversation{ID: "av-group", IsGroup: true, Participants: []domain.Participant{{ID: avatarMeID, IsMe: true}, {ID: "g1", HasContact: true}}}
	threeWay := domain.Conversation{ID: "av-three", Participants: []domain.Participant{
		{ID: avatarMeID, IsMe: true}, {ID: "t1", HasContact: true}, {ID: "t2", HasContact: true},
	}}
	addConversations(t, c, group, threeWay)
	for _, id := range []string{group.ID, threeWay.ID, "av-unknown"} {
		if c.Avatar(id) != nil {
			t.Fatalf("Avatar(%s) is not nil", id)
		}
	}
	c.av.mu.Lock()
	queued := len(c.av.local) + len(c.av.phone)
	c.av.mu.Unlock()
	if queued != 0 {
		t.Fatalf("%d wants queued for conversations that never have a photo", queued)
	}
}

// §13.1: a number the phone does not know as a contact has no photo, so the
// phone is never asked about it, even with a photo on offer.
func TestNonContactIsNeverAskedAndShowsInitials(t *testing.T) {
	h, c := readyWithPhotos(t)
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	stranger := oneToOne(0)
	stranger.Participants[1].HasContact = false
	addConversations(t, c, stranger, oneToOne(1))

	if c.Avatar(stranger.ID) != nil {
		t.Fatal("a non-contact has a photo")
	}
	eventually(t, "the contact's photo shows", func() bool { return c.Avatar(avConvID(1)) != nil })
	eventually(t, "the worker is idle", func() bool { return workerIdle(c) })
	if c.Avatar(stranger.ID) != nil {
		t.Fatal("a non-contact has a photo after the batch")
	}
	calls, _ := h.spy.thumbHistory()
	for _, ids := range calls {
		if slices.Contains(ids, avPID(0)) {
			t.Fatal("the phone was asked about a non-contact")
		}
	}
	if len(calls) == 0 {
		t.Fatal("the contact was never asked for: the test proves nothing")
	}
}

// §13.1/§13.5: at most AvatarBatchSize IDs per request, one request in
// flight, the most recently shown first; wants pushed out by AvatarLRUSize
// newer ones (cells scrolled away) are dropped; nothing before the paint.
func TestAvatarBatchesNewestFirstOneInFlight(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	const shown = 40
	for i := range shown {
		addConversations(t, c, oneToOne(i))
	}
	gate := make(chan struct{})
	h.spy.answerThumbs(func(ctx context.Context, ids []string) (map[string][]byte, error) {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return map[string][]byte{}, nil
	})
	for i := range shown { // scrolling down the list: 39 is the last shown
		c.Avatar(avConvID(i))
	}
	eventually(t, "cache lookups done, phone batches waiting for the paint", func() bool {
		c.av.mu.Lock()
		defer c.av.mu.Unlock()
		return len(c.av.local) == 0 && len(c.av.phone) == config.AvatarLRUSize && !c.av.running
	})
	if calls, _ := h.spy.thumbHistory(); len(calls) != 0 {
		t.Fatal("the phone was asked before the first paint")
	}

	c.markPainted()
	eventually(t, "the first batch is in flight", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 1 })
	close(gate)
	eventually(t, "both batches answered", func() bool {
		calls, _ := h.spy.thumbHistory()
		return len(calls) == 2 && workerIdle(c)
	})
	calls, peak := h.spy.thumbHistory()
	if peak != 1 {
		t.Fatalf("%d requests in flight at once, want 1", peak)
	}
	if len(calls[0]) != config.AvatarBatchSize || len(calls[1]) != config.AvatarLRUSize-config.AvatarBatchSize {
		t.Fatalf("batch sizes %d and %d, want %d then %d", len(calls[0]), len(calls[1]), config.AvatarBatchSize, config.AvatarLRUSize-config.AvatarBatchSize)
	}
	asked := map[string]bool{}
	for _, call := range calls {
		for _, id := range call {
			if asked[id] {
				t.Fatalf("%s asked twice", id)
			}
			asked[id] = true
		}
	}
	for i := range shown {
		dropped := i < shown-config.AvatarLRUSize
		if asked[avPID(i)] == dropped {
			t.Fatalf("participant %d: asked = %v, want %v (only the %d most recent)", i, asked[avPID(i)], !dropped, config.AvatarLRUSize)
		}
	}
	for _, id := range calls[0] {
		var n int
		_, _ = fmt.Sscanf(id, "av-p%02d", &n)
		if n < shown-config.AvatarBatchSize {
			t.Fatalf("first batch holds %s, want the %d most recent", id, config.AvatarBatchSize)
		}
	}
}

func TestAvatarCooldownAfterThePhoneDidNotAnswer(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	notResponding := errors.New("phone not responding") // domain.ErrPhoneNotResponding with T1
	h.spy.answerThumbs(func(context.Context, []string) (map[string][]byte, error) { return nil, notResponding })

	c.Avatar(avConvID(0))
	eventually(t, "one failed request", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 1 && workerIdle(c) })
	c.Avatar(avConvID(0))
	eventually(t, "worker idle", func() bool { return workerIdle(c) })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 1 {
		t.Fatalf("asked %d times during the cooldown, want 1", len(calls))
	}

	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	h.advance(config.AvatarCooldown)
	c.Avatar(avConvID(0))
	eventually(t, "the photo after the cooldown", func() bool { return c.Avatar(avConvID(0)) != nil })
}

// A cancel or a lost connection says nothing about the phone: no cooldown.
func TestAvatarNoCooldownAfterCancelOrDisconnect(t *testing.T) {
	for _, failure := range []error{context.Canceled, domain.ErrNotConnected} {
		t.Run(failure.Error(), func(t *testing.T) {
			h, c := readyWithPhotos(t)
			addConversations(t, c, oneToOne(0))
			h.spy.answerThumbs(func(context.Context, []string) (map[string][]byte, error) { return nil, failure })
			c.Avatar(avConvID(0))
			eventually(t, "one failed request", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 1 && workerIdle(c) })
			h.spy.answerThumbs(answerAll(phonePhoto(t)))
			c.Avatar(avConvID(0)) // the next kick retries at once
			eventually(t, "the photo without a cooldown", func() bool { return c.Avatar(avConvID(0)) != nil })
		})
	}
}

// R-IN-5: only the requested IDs are read; refused bytes are "no photo",
// counted, and cached as such.
func TestAvatarHostileAnswer(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	h.spy.answerThumbs(func(_ context.Context, ids []string) (map[string][]byte, error) {
		return map[string][]byte{ids[0]: []byte("GIF89a not a photo"), "av-unrequested": phonePhoto(t)}, nil
	})
	c.Avatar(avConvID(0))
	eventually(t, "answer stored", func() bool {
		_, ok, _ := c.cache().Avatar(avPID(0))
		return ok && workerIdle(c)
	})
	if c.Avatar(avConvID(0)) != nil {
		t.Fatal("refused bytes became a photo")
	}
	if n := c.AvatarRejections(); n != 1 {
		t.Fatalf("%d rejections counted, want 1", n)
	}
	if rec, _, _ := c.cache().Avatar(avPID(0)); len(rec.JPEG) != 0 {
		t.Fatal("refused bytes were cached")
	}
	if _, ok, _ := c.cache().Avatar("av-unrequested"); ok {
		t.Fatal("a photo for an unrequested ID was cached")
	}
}

// §13.4: a stale photo is shown and asked again; an empty answer replaces it.
func TestStalePhotoIsRefreshedAndCanBeRemoved(t *testing.T) {
	h, c := readyWithPhotos(t)
	changes := watchAvatars(c)
	addConversations(t, c, oneToOne(0))
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	c.Avatar(avConvID(0))
	eventually(t, "the photo shows", func() bool { return c.Avatar(avConvID(0)) != nil })

	h.spy.answerThumbs(func(context.Context, []string) (map[string][]byte, error) { return map[string][]byte{}, nil })
	h.advance(config.AvatarRefreshAfter + time.Hour)
	if c.Avatar(avConvID(0)) == nil {
		t.Fatal("a stale photo is not shown while it is asked again")
	}
	eventually(t, "the removed photo turns to initials", func() bool { return c.Avatar(avConvID(0)) == nil })
	if changes.count(avConvID(0)) < 2 {
		t.Fatal("no AvatarChanged when the photo was removed")
	}
	if rec, ok, _ := c.cache().Avatar(avPID(0)); !ok || len(rec.JPEG) != 0 {
		t.Fatal("the cache still holds the removed photo")
	}
}

func TestClearCacheForgetsPhotos(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	c.Avatar(avConvID(0))
	eventually(t, "the photo shows", func() bool { return c.Avatar(avConvID(0)) != nil })
	c.ClearCache()
	eventually(t, "photos forgotten", func() bool {
		c.av.mu.Lock()
		defer c.av.mu.Unlock()
		return c.av.lru.len() == 0
	})
	if _, ok, _ := c.cache().Avatar(avPID(0)); ok {
		t.Fatal("the photo survived Clear local cache")
	}
}

// §13.4: memory mode writes nothing; photos live in the LRU, and one the LRU
// dropped is not asked of the phone again this session.
func TestMemoryModeKeepsPhotosInRAMOnly(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.pair()
	h.stop()
	h.openErrs = []error{cache.ErrCacheUnavailable}
	c := h.start()
	c.UseHere() // a relaunch starts paused (§15.3)
	h.waitReady()
	c.markPainted()
	addConversations(t, c, oneToOne(0))
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	c.Avatar(avConvID(0))
	eventually(t, "the photo shows", func() bool { return c.Avatar(avConvID(0)) != nil })
	if _, ok, _ := c.cache().Avatar(avPID(0)); ok {
		t.Fatal("memory mode cached a photo")
	}

	c.av.mu.Lock()
	c.av.lru.remove(avPID(0))
	c.av.mu.Unlock()
	c.Avatar(avConvID(0))
	eventually(t, "worker idle", func() bool { return workerIdle(c) })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 1 {
		t.Fatalf("the phone was asked %d times, want 1 this session", len(calls))
	}
}

func TestNoPhotoRequestWhileNotReady(t *testing.T) {
	h := newHarness(t)
	c := h.start() // unpaired
	c.markPainted()
	addConversations(t, c, oneToOne(0))
	c.Avatar(avConvID(0))
	eventually(t, "worker idle", func() bool { return workerIdle(c) })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 0 {
		t.Fatal("the phone was asked while unpaired")
	}
}

// §13.1: photo batches wait behind the outbox drain.
func TestNoPhotoRequestDuringOutboxDrain(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	c.mu.Lock()
	c.draining = true
	c.mu.Unlock()
	c.Avatar(avConvID(0))
	eventually(t, "worker idle", func() bool { return workerIdle(c) })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 0 {
		t.Fatal("the phone was asked during an outbox drain")
	}
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	c.endDrain()
	c.kickAvatars() // the lane queues this kick right behind the drain
	eventually(t, "the photo after the drain", func() bool { return c.Avatar(avConvID(0)) != nil })
}

// More cells bound than the LRU holds (list photos on, a tall window), with
// a UI that re-binds every cell on each AvatarChanged: the photos must reach
// a fixed point, not evict, reload and re-bind each other forever.
func TestMoreBoundCellsThanLRUReachAFixedPoint(t *testing.T) {
	h, c := readyWithPhotos(t)
	const bound = config.AvatarLRUSize + 8
	ids := make([]string, bound)
	for i := range bound {
		addConversations(t, c, oneToOne(i))
		ids[i] = avConvID(i)
	}
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	var changes atomic.Int32
	rebind := make(chan struct{}, 1)
	c.Subscribe(func(ch view.Change) {
		if ch.Kind == view.AvatarChanged {
			changes.Add(1)
			select { // the UI re-binds on its own goroutine, never in the listener
			case rebind <- struct{}{}:
			default:
			}
		}
	})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { // the worst UI: every AvatarChanged re-binds every visible cell
		defer close(done)
		for {
			select {
			case <-rebind:
				for _, id := range ids {
					c.Avatar(id)
				}
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })
	for _, id := range ids {
		c.Avatar(id)
	}
	eventually(t, "every bound cell shows its photo", func() bool {
		for _, id := range ids {
			if c.Avatar(id) == nil {
				return false
			}
		}
		return true
	})
	settled := changes.Load()
	time.Sleep(200 * time.Millisecond)
	for _, id := range ids {
		c.Avatar(id) // one more full bind pass
	}
	time.Sleep(100 * time.Millisecond)
	if n := changes.Load(); n != settled {
		t.Fatalf("AvatarChanged kept coming after every photo showed: %d then %d", settled, n)
	}
	if calls, _ := h.spy.thumbHistory(); len(calls) > bound {
		t.Fatalf("%d phone requests for %d photos: the photos are being reloaded", len(calls), bound)
	}
}

// "No photo" is remembered in RAM: binds neither ask again nor send
// AvatarChanged until the answer is stale.
func TestNoPhotoIsNotAskedAgainUntilStale(t *testing.T) {
	h, c := readyWithPhotos(t)
	changes := watchAvatars(c)
	addConversations(t, c, oneToOne(0))
	c.Avatar(avConvID(0)) // the default script answers "no photo"
	eventually(t, "answer stored", func() bool {
		_, ok, _ := c.cache().Avatar(avPID(0))
		return ok && workerIdle(c)
	})
	counting := &countingAvatars{Store: c.cache()}
	c.mu.Lock()
	c.store = counting
	c.mu.Unlock()
	for range 5 {
		if c.Avatar(avConvID(0)) != nil {
			t.Fatal("a photo for a no-photo answer")
		}
	}
	eventually(t, "worker idle", func() bool { return workerIdle(c) })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 1 || changes.count(avConvID(0)) != 0 {
		t.Fatalf("%d requests and %d AvatarChanged for one no-photo answer, want 1 and 0", len(calls), changes.count(avConvID(0)))
	}
	if n := counting.reads.Load(); n != 0 {
		t.Fatalf("%d cache reads for a no-photo known in RAM, want 0", n)
	}
	h.advance(config.AvatarRefreshAfter + time.Hour)
	c.Avatar(avConvID(0))
	eventually(t, "asked again once stale", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 2 })
}

// A photo that arrives after Clear local cache or Logout must land nowhere.
func TestInFlightPhotoAfterWipeIsDropped(t *testing.T) {
	for name, wipe := range map[string]func(*Controller){
		"clear cache": (*Controller).ClearCache,
		"logout":      (*Controller).Logout,
	} {
		t.Run(name, func(t *testing.T) {
			h, c := readyWithPhotos(t)
			addConversations(t, c, oneToOne(0))
			gate := make(chan struct{})
			photo := phonePhoto(t)
			h.spy.answerThumbs(func(_ context.Context, ids []string) (map[string][]byte, error) {
				<-gate // the answer is late: the wipe happens meanwhile
				return map[string][]byte{ids[0]: bytes.Clone(photo)}, nil
			})
			c.Avatar(avConvID(0))
			eventually(t, "request in flight", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 1 })
			wipe(c)
			eventually(t, "photos reset", func() bool {
				c.av.mu.Lock()
				defer c.av.mu.Unlock()
				return c.av.generation > 0
			})
			close(gate)
			eventually(t, "worker idle", func() bool { return workerIdle(c) })
			c.av.mu.Lock()
			n := c.av.lru.len()
			c.av.mu.Unlock()
			if n != 0 {
				t.Fatal("the late photo reached the LRU")
			}
			if _, ok, _ := c.cache().Avatar(avPID(0)); ok {
				t.Fatal("the late photo reached the new cache")
			}
			if c.Avatar(avConvID(0)) != nil {
				t.Fatal("Avatar shows a photo after the wipe")
			}
		})
	}
}

func TestLRUKeepsCellsInUseAndShrinksBack(t *testing.T) {
	l := newAvatarLRU(2)
	now := time.Now()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	for _, id := range []string{"a", "b", "c"} {
		l.put(id, img, now, now)
	}
	if l.len() != 3 {
		t.Fatalf("len = %d, want 3: entries in use are not evicted", l.len())
	}
	later := now.Add(config.AvatarInUseFor)
	l.get("c", later)
	l.put("d", img, later, later)
	if l.len() != 2 || !l.has("c") || !l.has("d") {
		t.Fatalf("after the reads aged: len %d, c %v, d %v; want the two recent ones", l.len(), l.has("c"), l.has("d"))
	}
	hard := newAvatarLRU(1)
	for i := range config.AvatarLRUHardCap + 5 {
		hard.put(fmt.Sprint(i), img, now, now)
	}
	if hard.len() != config.AvatarLRUHardCap {
		t.Fatalf("len = %d, want the hard cap %d", hard.len(), config.AvatarLRUHardCap)
	}
}

// countingAvatars counts the avatar reads that reach the cache.
type countingAvatars struct {
	cache.Store
	reads atomic.Int32
}

func (s *countingAvatars) Avatar(participantID string) (cache.Avatar, bool, error) {
	s.reads.Add(1)
	return s.Store.Avatar(participantID)
}

// A wipe between the generation check and the cache write: the photo must
// not reach the new cache (it is written to the store its work began with,
// which the wipe closed), nor the LRU.
func TestWipeBetweenCheckAndWriteLeavesTheNewCacheClean(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	var once sync.Once
	c.beforeAvatarPut = func() { once.Do(func() { c.wipeCache(true, true) }) } // what ClearCache runs
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	c.Avatar(avConvID(0))
	eventually(t, "answer handled", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 1 && workerIdle(c) })
	if _, ok, _ := c.cache().Avatar(avPID(0)); ok {
		t.Fatal("a photo fetched before the wipe was written into the new cache")
	}
	c.av.mu.Lock()
	n := c.av.lru.len()
	c.av.mu.Unlock()
	if n != 0 {
		t.Fatal("a photo fetched before the wipe reached the LRU")
	}
}

// A batch the port refuses as a bad request is not re-sent on every bind.
func TestRefusedBatchIsNotAskedAgainOnEveryBind(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	h.spy.answerThumbs(func(context.Context, []string) (map[string][]byte, error) { return nil, domain.ErrInvalidArgument })
	c.Avatar(avConvID(0))
	eventually(t, "one refused request", func() bool { calls, _ := h.spy.thumbHistory(); return len(calls) == 1 && workerIdle(c) })
	for range 5 {
		c.Avatar(avConvID(0))
	}
	eventually(t, "worker idle", func() bool { return workerIdle(c) })
	if calls, _ := h.spy.thumbHistory(); len(calls) != 1 {
		t.Fatalf("a refused batch was sent %d times, want 1", len(calls))
	}
}

// A bind during the wipe, after the first reset and before the old store is
// wiped, loads a pre-wipe photo from the old file: the final reset must drop
// it, so nothing from the cleared cache shows from RAM.
func TestBindDuringWipeLeavesNoPreWipePhotoInRAM(t *testing.T) {
	h, c := readyWithPhotos(t)
	addConversations(t, c, oneToOne(0))
	h.spy.answerThumbs(answerAll(phonePhoto(t)))
	c.Avatar(avConvID(0))
	eventually(t, "photo cached", func() bool { return c.Avatar(avConvID(0)) != nil && workerIdle(c) })
	c.av.mu.Lock()
	c.av.lru.remove(avPID(0)) // the next bind reads the cache file
	c.av.mu.Unlock()

	c.afterAvatarReset = func() {
		c.Avatar(avConvID(0)) // the window still lists it
		eventually(t, "the old record loaded during the wipe", func() bool {
			c.av.mu.Lock()
			defer c.av.mu.Unlock()
			return c.av.lru.has(avPID(0)) && !c.av.running
		})
	}
	c.wipeCache(true, true) // what ClearCache runs
	c.afterAvatarReset = nil
	c.av.mu.Lock()
	n := c.av.lru.len()
	c.av.mu.Unlock()
	if n != 0 {
		t.Fatal("a photo from the cleared cache is still in RAM")
	}
}
