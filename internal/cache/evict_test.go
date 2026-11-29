package cache

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func thread(id string, activity, n, size int) threadView {
	t := threadView{convID: id, lastActivity: base.Add(time.Duration(activity) * time.Hour)}
	for i := range n {
		t.messages = append(t.messages, messageView{id: fmt.Sprintf("%s-%d", id, i), timestamp: base.Add(time.Duration(i) * time.Second), size: size})
	}
	return t
}

func TestEvictionConversationCap(t *testing.T) {
	limit := caps{conversations: 2, perConversation: 100, bytes: 1 << 30}
	for _, tc := range []struct {
		threads int
		dropped []string
	}{{1, nil}, {2, nil}, {3, []string{"c0"}}, {4, []string{"c1", "c0"}}} {
		var threads []threadView
		for i := range tc.threads {
			threads = append(threads, thread(fmt.Sprintf("c%d", i), i, 1, 1))
		}
		plan := planEvictionWith(threads, limit)
		if fmt.Sprint(plan.conversations) != fmt.Sprint(tc.dropped) {
			t.Errorf("%d threads: dropped %v, want %v", tc.threads, plan.conversations, tc.dropped)
		}
	}
}

func TestEvictionPerConversationCap(t *testing.T) {
	limit := caps{conversations: 10, perConversation: 3, bytes: 1 << 30}
	for _, tc := range []struct{ n, dropped int }{{2, 0}, {3, 0}, {4, 1}, {10, 7}} {
		plan := planEvictionWith([]threadView{thread("c", 0, tc.n, 1)}, limit)
		got := plan.messages["c"]
		if len(got) != tc.dropped {
			t.Fatalf("%d messages: dropped %d, want %d", tc.n, len(got), tc.dropped)
		}
		for i, id := range got { // always the oldest
			if id != fmt.Sprintf("c-%d", i) {
				t.Fatalf("dropped %v, want the oldest first", got)
			}
		}
	}
}

func TestEvictionSizeCapDropsOldestOfLeastActive(t *testing.T) {
	threads := []threadView{thread("recent", 2, 4, 10), thread("stale", 1, 4, 10)} // 80 bytes in all
	for _, tc := range []struct {
		cap    int
		stale  int
		recent int
	}{ // over the cap, it trims to the cap minus 10% headroom
		{80, 0, 0}, // at the cap: nothing
		{79, 1, 0}, // target 72
		{40, 4, 1}, // target 36
		{30, 4, 2}, // target 27
	} {
		plan := planEvictionWith(threads, caps{conversations: 10, perConversation: 100, bytes: tc.cap})
		if len(plan.messages["stale"]) != tc.stale || len(plan.messages["recent"]) != tc.recent {
			t.Errorf("cap %d: dropped stale=%d recent=%d, want %d/%d", tc.cap,
				len(plan.messages["stale"]), len(plan.messages["recent"]), tc.stale, tc.recent)
		}
		if slices.Contains(plan.messages["recent"], "recent-3") {
			t.Errorf("cap %d: the newest message was evicted", tc.cap)
		}
	}
}
