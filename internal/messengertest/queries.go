package messengertest

import (
	"testing"

	"messages-native/internal/domain"
)

func testListConversations(t *testing.T, newMessenger factory, _ config) {
	m := pairAndConnect(t, newMessenger)
	ctx := testContext(t, EventTimeout)

	_, err := m.ListConversations(ctx, 0)
	expectErr(t, "ListConversations(0)", err, domain.ErrInvalidArgument)

	list, err := m.ListConversations(ctx, conversationLimit)
	if err != nil {
		t.Fatalf("ListConversations: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("no conversations: the backend under test needs at least one")
	}
	if len(list) > conversationLimit {
		t.Fatalf("got %d conversations, limit %d", len(list), conversationLimit)
	}
	seen := make(map[string]bool, len(list))
	for i, conv := range list {
		if conv.ID == "" || seen[conv.ID] {
			t.Fatalf("conversation %d: empty or duplicate ID", i)
		}
		seen[conv.ID] = true
		if i > 0 && conv.LastActivity.After(list[i-1].LastActivity) {
			t.Fatalf("conversation %d is more recent than %d: not sorted by last activity", i, i-1)
		}
	}

	tiny, err := m.ListConversations(ctx, tinyLimit)
	if err != nil || len(tiny) != tinyLimit {
		t.Fatalf("ListConversations(%d): %d results, err %v", tinyLimit, len(tiny), err)
	}
}

func testFetchMessages(t *testing.T, newMessenger factory, _ config) {
	m := pairAndConnect(t, newMessenger)
	ctx := testContext(t, EventTimeout)
	conv := firstConversation(t, m)

	_, err := m.FetchMessages(ctx, conv.ID, nil, 0)
	expectErr(t, "FetchMessages(limit 0)", err, domain.ErrInvalidArgument)
	_, err = m.FetchMessages(ctx, "no-such-conversation", nil, messageLimit)
	expectErr(t, "FetchMessages(unknown)", err, domain.ErrConversationNotFound)

	msgs, err := m.FetchMessages(ctx, conv.ID, nil, messageLimit)
	if err != nil {
		t.Fatalf("FetchMessages: %v", err)
	}
	if len(msgs) > messageLimit {
		t.Fatalf("got %d messages, limit %d", len(msgs), messageLimit)
	}
	for i, msg := range msgs {
		if msg.ID == "" || msg.ConvID != conv.ID {
			t.Fatalf("message %d: empty ID or wrong conversation", i)
		}
		if i > 0 && msg.Timestamp.Before(msgs[i-1].Timestamp) {
			t.Fatalf("message %d is older than %d: not oldest first", i, i-1)
		}
	}
}

// testFetchMessagesPaging checks that a "before" page holds only messages
// older than the anchor, in order, and is not trivially empty.
func testFetchMessagesPaging(t *testing.T, newMessenger factory, _ config) {
	m := pairAndConnect(t, newMessenger)
	ctx := testContext(t, EventTimeout)
	conv := firstConversation(t, m)

	newest, err := m.FetchMessages(ctx, conv.ID, nil, tinyLimit)
	if err != nil {
		t.Fatalf("FetchMessages(newest): %v", err)
	}
	if len(newest) == 0 {
		t.Skip("conversation has no messages")
	}
	anchor := newest[0]
	older, err := m.FetchMessages(ctx, conv.ID, domain.RefOf(anchor), messageLimit)
	if err != nil {
		t.Fatalf("FetchMessages(before): %v", err)
	}
	for i, msg := range older {
		if msg.ID == anchor.ID || msg.Timestamp.After(anchor.Timestamp) {
			t.Fatalf("older page message %d is not older than the anchor", i)
		}
		if i > 0 && msg.Timestamp.Before(older[i-1].Timestamp) {
			t.Fatalf("older page message %d out of order", i)
		}
	}

	// With two messages, the page before the newer one must contain the older.
	pair, err := m.FetchMessages(ctx, conv.ID, nil, pagingPairLimit)
	if err != nil {
		t.Fatalf("FetchMessages(newest %d): %v", pagingPairLimit, err)
	}
	if len(pair) < pagingPairLimit {
		return
	}
	page, err := m.FetchMessages(ctx, conv.ID, domain.RefOf(pair[1]), messageLimit)
	if err != nil {
		t.Fatalf("FetchMessages(before newest): %v", err)
	}
	for _, msg := range page {
		if msg.ID == pair[0].ID {
			return
		}
	}
	t.Fatal("the page before the newest message does not contain the one just older")
}

func firstConversation(t *testing.T, m domain.Messenger) domain.Conversation {
	t.Helper()
	list, err := m.ListConversations(testContext(t, EventTimeout), tinyLimit)
	if err != nil || len(list) == 0 {
		t.Fatalf("need one conversation: %d results, err %v", len(list), err)
	}
	return list[0]
}
