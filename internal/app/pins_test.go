package app

import (
	"fmt"
	"testing"
	"time"

	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

func pinIDs(convs []domain.Conversation) string {
	ids := make([]string, len(convs))
	for i, c := range convs {
		ids[i] = c.ID
	}
	return fmt.Sprint(ids)
}

// ADR §12: phone pins first (list order), minus local unpins, then local pins
// by pin time; at most config.MaxPinned.
func TestPinnedMergeOrderAndCap(t *testing.T) {
	c := New(Deps{})
	now := time.Now()
	conv := func(id string, minutes int, phonePinned bool) domain.Conversation {
		return domain.Conversation{ID: id, LastActivity: now.Add(time.Duration(minutes) * time.Minute), Pinned: phonePinned}
	}
	c.window.UpsertConversations([]domain.Conversation{
		conv("p1", 9, true), conv("p2", 8, true), conv("p3", 7, true),
		conv("l1", 6, false), conv("l2", 5, false), conv("n", 4, false),
	})
	c.pins = map[string]cache.PinOverride{
		"p3": {ConvID: "p3", State: cache.UnpinLocal, At: now},
		"l1": {ConvID: "l1", State: cache.PinLocal, At: now.Add(2 * time.Second)},
		"l2": {ConvID: "l2", State: cache.PinLocal, At: now.Add(time.Second)},
	}
	if got := pinIDs(c.Pinned()); got != "[p1 p2 l2 l1]" {
		t.Fatalf("pinned %s, want [p1 p2 l2 l1]", got)
	}
	if !c.IsLocalPin("l1") || c.IsLocalPin("p1") || c.IsLocalPin("p3") {
		t.Fatal("IsLocalPin wrong")
	}
	var many []domain.Conversation
	for i := range config.MaxPinned + 3 {
		many = append(many, conv(fmt.Sprintf("x%d", i), -i, true))
	}
	c.window.UpsertConversations(many)
	if n := len(c.Pinned()); n != config.MaxPinned {
		t.Fatalf("%d pinned, want the cap %d", n, config.MaxPinned)
	}
}

// A desktop pin is stored sealed in the cache, survives a restart, and an
// unpin back to the phone's state removes the override.
func TestSetPinnedPersistsAndInherits(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := firstConv(t, c)
	c.SetPinned(id, true)
	eventually(t, "pinned locally", func() bool { return c.IsLocalPin(id) && pinIDs(c.Pinned()) == "["+id+"]" })
	h.stop()

	c = h.start()
	if !c.IsLocalPin(id) {
		t.Fatal("the local pin did not survive a restart")
	}
	c.SetPinned(id, false) // the phone does not pin it: back to inherit
	eventually(t, "unpinned", func() bool { return !c.IsLocalPin(id) && len(c.Pinned()) == 0 })
	pins, err := c.cache().PinOverrides()
	if err != nil || len(pins) != 0 {
		t.Fatalf("overrides %+v %v, want none (inherit)", pins, err)
	}
}

// When the phone's state comes to match an override, the override is dropped.
func TestOverrideDroppedWhenPhoneAgrees(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	conv := c.Conversations()[0]
	c.SetPinned(conv.ID, true)
	eventually(t, "local pin", func() bool { return c.IsLocalPin(conv.ID) })
	conv.Pinned = true // the user pinned it on the phone too
	c.onConversation(conv)
	if c.IsLocalPin(conv.ID) {
		t.Fatal("override kept although the phone now agrees")
	}
	if pinIDs(c.Pinned()) != "["+conv.ID+"]" {
		t.Fatal("still pinned through the phone")
	}
}

// Overrides go with the cache: logout leaves none.
func TestLogoutDropsPinOverrides(t *testing.T) {
	h := newHarness(t)
	c := h.start()
	h.pair()
	id := firstConv(t, c)
	c.SetPinned(id, true)
	eventually(t, "local pin", func() bool { return c.IsLocalPin(id) })
	c.Logout()
	eventually(t, "logged out", func() bool { return !c.Status().Paired })
	if c.IsLocalPin(id) || len(c.Pinned()) != 0 {
		t.Fatal("pin overrides survived the logout")
	}
}
