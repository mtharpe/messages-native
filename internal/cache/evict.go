package cache

import (
	"cmp"
	"slices"
	"time"

	"messages-native/internal/config"
)

// caps are the cache size limits (docs/architecture.md §11.4).
type caps struct {
	conversations   int
	perConversation int
	bytes           int
}

// target is where eviction trims to once a cap is exceeded (headroom).
func (c caps) target() caps {
	cut := func(n int) int { return n - n*config.CacheEvictHeadroomPercent/100 }
	return caps{conversations: cut(c.conversations), perConversation: cut(c.perConversation), bytes: cut(c.bytes)}
}

func defaultCaps() caps {
	return caps{
		conversations:   config.CacheMaxConversations,
		perConversation: config.CacheMaxMessagesPerConversation,
		bytes:           config.CacheSoftCapBytes,
	}
}

// messageView and threadView describe what eviction needs to know, without
// decrypting text: an ID (the record key for bbolt), a time and a size.
type messageView struct {
	id        string
	timestamp time.Time
	size      int
}

type threadView struct {
	convID       string // the conversation ID (memory) or its record key (bbolt)
	lastActivity time.Time
	messages     []messageView
}

// evictionPlan lists what to drop: whole conversations, and single messages.
type evictionPlan struct {
	conversations []string
	messages      map[string][]string
}

func (p evictionPlan) empty() bool { return len(p.conversations) == 0 && len(p.messages) == 0 }

// planEvictionWith keeps the most recently active conversations and the
// newest messages: it drops conversations beyond the cap, then the oldest
// messages of each kept conversation beyond its cap, then, while the total
// size is over the soft cap, the oldest messages of the least recently active
// conversations. The newest message overall is never the first to go.
func planEvictionWith(threads []threadView, limit caps) evictionPlan {
	plan := evictionPlan{messages: map[string][]string{}}
	threads = slices.Clone(threads)
	slices.SortFunc(threads, func(a, b threadView) int {
		if c := b.lastActivity.Compare(a.lastActivity); c != 0 {
			return c
		}
		return cmp.Compare(a.convID, b.convID)
	})
	keep := limit.target()
	if len(threads) > limit.conversations {
		for _, t := range threads[keep.conversations:] {
			plan.conversations = append(plan.conversations, t.convID)
		}
		threads = threads[:keep.conversations]
	}

	total := 0
	kept := make([][]messageView, len(threads)) // oldest first
	for i, t := range threads {
		msgs := slices.Clone(t.messages)
		slices.SortFunc(msgs, func(a, b messageView) int {
			if c := a.timestamp.Compare(b.timestamp); c != 0 {
				return c
			}
			return cmp.Compare(a.id, b.id)
		})
		if len(msgs) > limit.perConversation {
			over := len(msgs) - keep.perConversation
			for _, m := range msgs[:over] {
				plan.messages[t.convID] = append(plan.messages[t.convID], m.id)
			}
			msgs = msgs[over:]
		}
		for _, m := range msgs {
			total += m.size
		}
		kept[i] = msgs
	}

	if total <= limit.bytes {
		return plan
	}
	for i := len(threads) - 1; i >= 0 && total > keep.bytes; i-- {
		msgs := kept[i]
		for len(msgs) > 0 && total > keep.bytes {
			plan.messages[threads[i].convID] = append(plan.messages[threads[i].convID], msgs[0].id)
			total -= msgs[0].size
			msgs = msgs[1:]
		}
	}
	return plan
}
