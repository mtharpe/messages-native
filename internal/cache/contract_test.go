package cache

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"messages-native/internal/domain"
)

// storeFactory builds a fresh Store with the given eviction caps.
type storeFactory func(t *testing.T, limit caps) Store

func memoryFactory(t *testing.T, limit caps) Store {
	s := NewMemory()
	s.(*memoryStore).limits = limit
	return s
}

func boltFactory(t *testing.T, limit caps) Store {
	s := openTestStore(t, t.TempDir(), testKey(t))
	s.(*boltStore).limits = limit
	return s
}

var factories = map[string]storeFactory{"memory": memoryFactory, "bolt": boltFactory}

// TestStoreContract runs the same behaviour checks on both implementations.
func TestStoreContract(t *testing.T) {
	cases := map[string]func(*testing.T, storeFactory){
		"conversations sorted and limited":   testConversations,
		"messages paged newest first":        testPaging,
		"paging ties on one timestamp":       testPagingTies,
		"newer pages oldest first":           testNewer,
		"message by ID":                      testMessageByID,
		"pin overrides":                      testPinOverrides,
		"evicted conversation drops its pin": testPinFollowsEviction,
		"upsert by ID":                       testUpsertByID,
		"tmp ID replacement":                 testReplaceTmpID,
		"delete message":                     testDeleteMessage,
		"outbox FIFO and replace":            testOutbox,
		"phone binding":                      testBindPhone,
		"input validation":                   testValidation,
		"eviction caps":                      testEvictionCaps,
		"closed store":                       testClosed,
	}
	for storeName, factory := range factories {
		for name, run := range cases {
			t.Run(storeName+"/"+name, func(t *testing.T) { run(t, factory) })
		}
	}
}

var base = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func conv(id string, minutes int) domain.Conversation {
	return domain.Conversation{
		ID: id, Name: "Name " + id, LastActivity: base.Add(time.Duration(minutes) * time.Minute),
		Participants: []domain.Participant{{ID: "p-" + id, Name: "P " + id, HasContact: true}, {ID: "me", IsMe: true}},
		Preview:      "preview " + id, Unread: minutes%2 == 0,
	}
}

func msg(convID string, i int) domain.Message {
	return domain.Message{
		ID: fmt.Sprintf("%s-m%04d", convID, i), ConvID: convID, SenderID: "p", SenderName: "P",
		Text: fmt.Sprintf("text %d", i), Timestamp: base.Add(time.Duration(i) * time.Second), Status: domain.StatusDelivered,
	}
}

func msgs(convID string, n int) []domain.Message {
	out := make([]domain.Message, n)
	for i := range out {
		out[i] = msg(convID, i)
	}
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testConversations(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	must(t, s.UpsertConversations([]domain.Conversation{conv("a", 1), conv("b", 3), conv("c", 2)}))
	must(t, s.UpsertConversations([]domain.Conversation{conv("a", 5)})) // a becomes the newest
	got, err := s.Conversations(10)
	must(t, err)
	if ids := convIDs(got); fmt.Sprint(ids) != "[a b c]" {
		t.Fatalf("order %v, want [a b c]", ids)
	}
	want := conv("a", 5)
	if g := got[0]; g.Name != want.Name || !g.LastActivity.Equal(want.LastActivity) || g.Preview != want.Preview ||
		len(g.Participants) != 2 || !g.Participants[1].IsMe || g.Unread != want.Unread ||
		!g.Participants[0].HasContact || g.Participants[1].HasContact {
		t.Fatalf("round trip changed the conversation: %+v", g)
	}
	top, err := s.Conversations(2)
	must(t, err)
	if len(top) != 2 {
		t.Fatalf("limit 2 gave %d", len(top))
	}
}

func convIDs(cs []domain.Conversation) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}

func testPaging(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	must(t, s.UpsertMessages("c1", msgs("c1", 120)))
	must(t, s.UpsertMessages("c2", msgs("c2", 5))) // must not leak into c1
	all := pageAll(t, s, "c1", 50)
	if len(all) != 120 {
		t.Fatalf("paged %d messages, want 120", len(all))
	}
	for i, m := range all {
		if want := msg("c1", 119-i); m.ID != want.ID || m.Text != want.Text || !m.Timestamp.Equal(want.Timestamp) || m.ConvID != "c1" {
			t.Fatalf("position %d: got %s, want %s", i, m.ID, want.ID)
		}
	}
	empty, err := s.Messages("unknown", nil, 50)
	must(t, err)
	if len(empty) != 0 {
		t.Fatal("unknown conversation returned messages")
	}
}

// pageAll walks a thread page by page with the exact cursor.
func pageAll(t *testing.T, s Store, convID string, size int) []domain.Message {
	t.Helper()
	var all []domain.Message
	var before *domain.MessageRef
	for range 1000 {
		page, err := s.Messages(convID, before, size)
		must(t, err)
		if len(page) == 0 {
			return all
		}
		all = append(all, page...)
		before = domain.RefOf(page[len(page)-1])
	}
	t.Fatal("paging did not end")
	return nil
}

// Messages sharing a timestamp across a page boundary are neither skipped
// nor repeated (group MMS and multi-part SMS often share one).
func testPagingTies(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	var batch []domain.Message
	for i := range 7 {
		m := msg("c", i)
		m.Timestamp = base // all at the same instant
		batch = append(batch, m)
	}
	later := msg("c", 7)
	later.Timestamp = base.Add(time.Millisecond)
	batch = append(batch, later)
	must(t, s.UpsertMessages("c", batch))
	for _, size := range []int{1, 2, 3, 5, 50} {
		all := pageAll(t, s, "c", size)
		seen := map[string]bool{}
		for _, m := range all {
			if seen[m.ID] {
				t.Fatalf("page size %d: %s repeated", size, m.ID)
			}
			seen[m.ID] = true
		}
		if len(all) != len(batch) || all[0].ID != later.ID {
			t.Fatalf("page size %d: got %d messages (first %s), want %d starting with the newest", size, len(all), all[0].ID, len(batch))
		}
	}
	if _, err := s.Messages("c", &domain.MessageRef{Timestamp: base}, 5); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("cursor without ID: got %v, want ErrInvalidArgument", err)
	}
}

// Newer walks forward from any message, exactly, including through ties.
func testNewer(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	batch := msgs("c", 10)
	for i := 3; i < 7; i++ {
		batch[i].Timestamp = base.Add(3 * time.Second) // a run of ties
	}
	must(t, s.UpsertMessages("c", batch))
	newestFirst := pageAll(t, s, "c", 50)
	for start := range newestFirst {
		var forward []domain.Message
		cursor := domain.RefOf(newestFirst[start]) // start messages are newer than it
		for range 100 {
			page, err := s.Newer("c", cursor, 2)
			must(t, err)
			if len(page) == 0 {
				break
			}
			forward = append(forward, page...)
			cursor = domain.RefOf(page[len(page)-1])
		}
		if len(forward) != start {
			t.Fatalf("from position %d: %d newer messages, want %d", start, len(forward), start)
		}
		for i, m := range forward { // the exact reverse of the backward walk
			if want := newestFirst[start-1-i]; m.ID != want.ID {
				t.Fatalf("from position %d: got %s at %d, want %s", start, m.ID, i, want.ID)
			}
		}
	}
	if _, err := s.Newer("c", nil, 5); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("nil cursor: got %v, want ErrInvalidArgument", err)
	}
}

func testMessageByID(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	m, ok, err := s.Message("c", msg("c", 1).ID)
	if err != nil || !ok || m.Text != msg("c", 1).Text {
		t.Fatalf("got %+v %v %v", m, ok, err)
	}
	if _, ok, err := s.Message("c", "missing"); ok || err != nil {
		t.Fatalf("missing message: ok=%v err=%v", ok, err)
	}
	if _, ok, _ := s.Message("other", msg("c", 1).ID); ok {
		t.Fatal("message found in another conversation")
	}
}

func testPinOverrides(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	c := conv("pinned-on-phone", 1)
	c.Pinned = true
	must(t, s.UpsertConversations([]domain.Conversation{c}))
	got, err := s.Conversations(10)
	if err != nil || len(got) != 1 || !got[0].Pinned {
		t.Fatalf("Pinned did not round-trip: %+v %v", got, err)
	}
	must(t, s.SetPinOverride("a", PinLocal, base))
	must(t, s.SetPinOverride("b", UnpinLocal, base.Add(time.Minute)))
	must(t, s.SetPinOverride("a", PinLocal, base.Add(time.Hour))) // replaces
	must(t, s.SetPinOverride("c", PinInherit, base))              // no-op
	pins, err := s.PinOverrides()
	must(t, err)
	byID := map[string]PinOverride{}
	for _, p := range pins {
		byID[p.ConvID] = p
	}
	if len(byID) != 2 || byID["a"].State != PinLocal || !byID["a"].At.Equal(base.Add(time.Hour)) || byID["b"].State != UnpinLocal {
		t.Fatalf("overrides %+v", pins)
	}
	must(t, s.SetPinOverride("a", PinInherit, base))
	pins, err = s.PinOverrides()
	if err != nil || len(pins) != 1 || pins[0].ConvID != "b" {
		t.Fatalf("after inherit: %+v %v", pins, err)
	}
	if err := s.SetPinOverride("", PinLocal, base); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("empty ID: %v", err)
	}
}

func testPinFollowsEviction(t *testing.T, f storeFactory) {
	s := f(t, caps{conversations: 1, perConversation: 10, bytes: 1 << 30})
	must(t, s.UpsertConversations([]domain.Conversation{conv("old", 1), conv("new", 2)}))
	must(t, s.SetPinOverride("old", PinLocal, base))
	must(t, s.SetPinOverride("new", PinLocal, base))
	must(t, s.Maintain()) // evicts "old"
	pins, err := s.PinOverrides()
	if err != nil || len(pins) != 1 || pins[0].ConvID != "new" {
		t.Fatalf("pins after eviction: %+v %v, want only new", pins, err)
	}
}

func testUpsertByID(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	m := msg("c", 1)
	m.Status = domain.StatusSending
	must(t, s.UpsertMessages("c", []domain.Message{m}))
	m.Status = domain.StatusDelivered
	m.Timestamp = m.Timestamp.Add(time.Hour) // the phone's time differs: the record moves
	must(t, s.UpsertMessages("c", []domain.Message{m}))
	got, err := s.Messages("c", nil, 10)
	must(t, err)
	if len(got) != 1 || got[0].Status != domain.StatusDelivered || !got[0].Timestamp.Equal(m.Timestamp) {
		t.Fatalf("got %+v, want one delivered message at the new time", got)
	}
}

func testReplaceTmpID(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	tmp := domain.NewTmpID()
	optimistic := domain.Message{ID: tmp, TmpID: tmp, Text: "hello", Timestamp: base, FromMe: true, Status: domain.StatusSending}
	must(t, s.UpsertMessages("c", []domain.Message{optimistic}))
	must(t, s.ReplaceTmpID("c", tmp, "real-1"))
	got, err := s.Messages("c", nil, 10)
	must(t, err)
	if len(got) != 1 || got[0].ID != "real-1" || got[0].TmpID != tmp || got[0].Text != "hello" {
		t.Fatalf("after replace: %+v", got)
	}
	must(t, s.ReplaceTmpID("c", tmp, "real-1")) // missing tmp ID: no error

	// The confirmed message arrived first: the tmp copy is dropped, no duplicate.
	tmp2 := domain.NewTmpID()
	must(t, s.UpsertMessages("c", []domain.Message{
		{ID: tmp2, TmpID: tmp2, Text: "again", Timestamp: base.Add(time.Second), FromMe: true},
		{ID: "real-2", TmpID: tmp2, Text: "again", Timestamp: base.Add(time.Second), FromMe: true, Status: domain.StatusSent},
	}))
	must(t, s.ReplaceTmpID("c", tmp2, "real-2"))
	got, err = s.Messages("c", nil, 10)
	must(t, err)
	if len(got) != 2 || got[0].ID != "real-2" || got[0].Status != domain.StatusSent {
		t.Fatalf("after replace with existing real ID: %+v", got)
	}
}

func testDeleteMessage(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	must(t, s.UpsertMessages("c", msgs("c", 3)))
	must(t, s.DeleteMessage("c", msg("c", 1).ID))
	must(t, s.DeleteMessage("c", "missing"))
	got, err := s.Messages("c", nil, 10)
	must(t, err)
	if len(got) != 2 || got[0].ID != msg("c", 2).ID || got[1].ID != msg("c", 0).ID {
		t.Fatalf("after delete: %v", got)
	}
}

func outboxItem(i int) domain.OutboxItem {
	return domain.OutboxItem{
		ID: fmt.Sprintf("o%d", i), ConvID: "c", Text: fmt.Sprintf("queued %d", i),
		CreatedAt: base.Add(time.Duration(i) * time.Minute), TmpID: domain.NewTmpID(), PairingHash: "pair-1",
	}
}

func testOutbox(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	for i := range 3 {
		must(t, s.EnqueueOutbox(outboxItem(i)))
	}
	first := outboxItem(0)
	first.Attempts = 1
	must(t, s.EnqueueOutbox(first)) // replaces in place, keeps FIFO position
	must(t, s.RemoveOutbox("o1"))
	must(t, s.RemoveOutbox("missing"))
	got, err := s.Outbox()
	must(t, err)
	if len(got) != 2 || got[0].ID != "o0" || got[0].Attempts != 1 || got[1].ID != "o2" {
		t.Fatalf("outbox %+v", got)
	}
	if g, w := got[1], outboxItem(2); g.Text != w.Text || g.ConvID != w.ConvID || !g.CreatedAt.Equal(w.CreatedAt) || g.PairingHash != w.PairingHash {
		t.Fatalf("round trip changed the item: %+v", g)
	}
}

func testBindPhone(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	must(t, s.BindPhone("phone-A"))
	must(t, s.BindPhone("phone-A"))
	if err := s.BindPhone("phone-B"); !errors.Is(err, ErrPhoneChanged) {
		t.Fatalf("other phone: got %v, want ErrPhoneChanged", err)
	}
	must(t, s.BindPhone("phone-A")) // the mismatch wrote nothing
}

func testValidation(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	calls := map[string]error{
		"empty conv ID":     s.UpsertConversations([]domain.Conversation{{}}),
		"zero limit":        errOf(s.Conversations(0)),
		"empty msg conv":    s.UpsertMessages("", msgs("c", 1)),
		"empty msg ID":      s.UpsertMessages("c", []domain.Message{{Text: "x"}}),
		"other conv":        s.UpsertMessages("c", []domain.Message{{ID: "m", ConvID: "d"}}),
		"negative limit":    errOf(s.Messages("c", nil, -1)),
		"empty outbox ID":   s.EnqueueOutbox(domain.OutboxItem{ConvID: "c", TmpID: "t"}),
		"empty outbox tmp":  s.EnqueueOutbox(domain.OutboxItem{ID: "o", ConvID: "c"}),
		"empty phone":       s.BindPhone(""),
		"empty replace tmp": s.ReplaceTmpID("c", "", "r"),
		"empty delete ID":   s.DeleteMessage("c", ""),
	}
	for name, err := range calls {
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("%s: got %v, want ErrInvalidArgument", name, err)
		}
	}
}

func errOf[T any](_ T, err error) error { return err }

func testEvictionCaps(t *testing.T, f storeFactory) {
	s := f(t, caps{conversations: 2, perConversation: 3, bytes: 1 << 30})
	must(t, s.UpsertConversations([]domain.Conversation{conv("old", 1), conv("mid", 2), conv("new", 3)}))
	for _, id := range []string{"old", "mid", "new"} {
		must(t, s.UpsertMessages(id, msgs(id, 5)))
	}
	must(t, s.Maintain())
	got, err := s.Conversations(10)
	must(t, err)
	if fmt.Sprint(convIDs(got)) != "[new mid]" {
		t.Fatalf("kept %v, want [new mid]", convIDs(got))
	}
	gone, err := s.Messages("old", nil, 10)
	must(t, err)
	if len(gone) != 0 {
		t.Fatal("messages of the evicted conversation remain")
	}
	kept, err := s.Messages("new", nil, 10)
	must(t, err)
	if len(kept) != 3 || kept[0].ID != msg("new", 4).ID || kept[2].ID != msg("new", 2).ID {
		t.Fatalf("kept %v, want the 3 newest", kept)
	}
}

func testClosed(t *testing.T, f storeFactory) {
	s := f(t, defaultCaps())
	must(t, s.Close())
	if err := s.UpsertMessages("c", msgs("c", 1)); !errors.Is(err, ErrClosed) {
		t.Fatalf("after close: got %v, want ErrClosed", err)
	}
	if _, err := s.Outbox(); !errors.Is(err, ErrClosed) {
		t.Fatalf("after close: got %v, want ErrClosed", err)
	}
}
