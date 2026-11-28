package gmclient

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

// ListConversations returns the inbox, most recent activity first.
func (c *Client) ListConversations(ctx context.Context, limit int) ([]domain.Conversation, error) {
	proto, err := c.queryProtocol(ctx, limit)
	if err != nil {
		return nil, err
	}
	resp, err := proto.ListConversations(ctx, &gmproto.ListConversationsRequest{
		Count:  int64(limit),
		Folder: gmproto.ListConversationsRequest_INBOX,
	})
	if err != nil {
		return nil, wrapErr(err)
	}
	list := make([]domain.Conversation, 0, len(resp.GetConversations()))
	for _, raw := range resp.GetConversations() {
		c.routing.learnConversation(raw)
		if conv, ok := convertConversation(raw); ok {
			list = append(list, conv)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].LastActivity.Equal(list[j].LastActivity) {
			return list[i].ID < list[j].ID
		}
		return list[i].LastActivity.After(list[j].LastActivity)
	})
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

// FetchMessages returns one page, oldest first: the newest page, or the one
// just older than before.
func (c *Client) FetchMessages(ctx context.Context, convID string, before *domain.MessageRef, limit int) ([]domain.Message, error) {
	proto, err := c.queryProtocol(ctx, limit)
	if err != nil {
		return nil, err
	}
	if _, err := c.resolveRoute(ctx, proto, convID); err != nil {
		return nil, err
	}
	resp, err := proto.FetchMessages(ctx, convID, int64(limit), cursorFor(before))
	if err != nil {
		return nil, wrapErr(err)
	}
	var page []domain.Message
	for _, raw := range resp.GetMessages() {
		msg, kind := convertMessage(raw, c.routing.senderName)
		if kind != kindMessage || msg.ConvID != convID || !olderThan(msg, before) {
			continue
		}
		page = append(page, msg)
	}
	sort.SliceStable(page, func(i, j int) bool {
		if page[i].Timestamp.Equal(page[j].Timestamp) {
			return page[i].ID < page[j].ID
		}
		return page[i].Timestamp.Before(page[j].Timestamp)
	})
	if len(page) > limit {
		page = page[len(page)-limit:]
	}
	return page, nil
}

// olderThan keeps a message on a "before" page (always true for the newest).
func olderThan(msg domain.Message, before *domain.MessageRef) bool {
	return before == nil || (msg.ID != before.ID && !msg.Timestamp.After(before.Timestamp))
}

// queryProtocol checks the common preconditions of a read.
func (c *Client) queryProtocol(ctx context.Context, limit int) (protocol, error) {
	proto, err := c.liveProtocol(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	return proto, nil
}

// resolveRoute returns the routing data of a conversation, asking the phone
// when it is not known yet (e.g. a conversation only in the cache).
func (c *Client) resolveRoute(ctx context.Context, proto protocol, convID string) (route, error) {
	if found, ok := c.routing.lookup(convID); ok {
		return found, nil
	}
	if convID == "" {
		return route{}, domain.ErrConversationNotFound
	}
	conv, err := proto.GetConversation(ctx, convID)
	if errors.Is(err, events.ErrRequestedEntityNotFound) || (err == nil && conv.GetConversationID() == "") {
		return route{}, domain.ErrConversationNotFound
	}
	if err != nil {
		return route{}, wrapErr(err)
	}
	c.routing.learnConversation(conv)
	found, _ := c.routing.lookup(convID)
	return found, nil
}
