package app

import (
	"slices"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// OpenConversation implements view.Backend: the newest cached page shows at
// once, then the newest page from the phone is merged in when Ready.
func (c *Controller) OpenConversation(convID string) {
	if convID == "" {
		return
	}
	c.mu.Lock()
	c.openConv = convID
	c.mu.Unlock()
	c.goWork(func() {
		page, err := c.cache().Messages(convID, nil, config.PageSize)
		if err != nil {
			page = nil
		}
		c.window.SetThread(convID, page, len(page) == config.PageSize)
		c.notify(threadChanged(convID))
		if c.isReady() {
			c.fetchNewest(convID)
		}
	})
}

// fetchNewest merges the phone's newest page into the window and the cache.
func (c *Controller) fetchNewest(convID string) {
	c.window.SetLoading(convID, true)
	c.notify(threadChanged(convID))
	defer func() {
		c.window.SetLoading(convID, false)
		c.notify(threadChanged(convID))
	}()
	ctx, cancel := c.requestCtx(config.RequestTimeout)
	defer cancel()
	msgs, err := c.messenger.FetchMessages(ctx, convID, nil, config.PageSize)
	if err != nil || len(msgs) == 0 {
		return
	}
	_ = c.cache().UpsertMessages(convID, msgs)
	if !c.window.Thread(convID).HasNewer {
		c.window.AppendNewer(convID, msgs, false)
	}
}

// LoadOlder implements view.Backend: one older page from the cache, topped
// up from the phone when the cache runs out and the phone is reachable.
func (c *Controller) LoadOlder(convID string) {
	c.goWork(func() {
		snap := c.window.Thread(convID)
		if len(snap.Messages) == 0 || !snap.HasOlder {
			return
		}
		cursor := domain.RefOf(snap.Messages[0])
		page, err := c.cache().Messages(convID, cursor, config.PageSize)
		if err != nil {
			page = nil
		}
		hasOlder := len(page) == config.PageSize
		// page is newest-first, the phone's is oldest-first: PrependOlder
		// sorts, so mixing them is fine (do not drop that sort).
		if !hasOlder && c.isReady() {
			fetched, more := c.fetchOlder(convID, oldestRef(cursor, page), config.PageSize-len(page))
			page, hasOlder = append(page, fetched...), more
		}
		c.window.PrependOlder(convID, page, hasOlder)
		c.notify(threadChanged(convID))
	})
}

// fetchOlder asks the phone for messages older than cursor and caches them.
func (c *Controller) fetchOlder(convID string, cursor *domain.MessageRef, limit int) ([]domain.Message, bool) {
	ctx, cancel := c.requestCtx(config.RequestTimeout)
	defer cancel()
	msgs, err := c.messenger.FetchMessages(ctx, convID, cursor, limit)
	if err != nil {
		return nil, true // unknown: let the user try again
	}
	_ = c.cache().UpsertMessages(convID, msgs)
	return msgs, len(msgs) == limit
}

// oldestRef is the cursor just past the oldest message seen so far.
func oldestRef(cursor *domain.MessageRef, newestFirst []domain.Message) *domain.MessageRef {
	if len(newestFirst) == 0 {
		return cursor
	}
	return domain.RefOf(newestFirst[len(newestFirst)-1])
}

// LoadNewer implements view.Backend, after the window dropped its newest part.
func (c *Controller) LoadNewer(convID string) {
	c.goWork(func() {
		snap := c.window.Thread(convID)
		if len(snap.Messages) == 0 || !snap.HasNewer {
			return
		}
		cursor := domain.RefOf(snap.Messages[len(snap.Messages)-1])
		page, err := c.cache().Newer(convID, cursor, config.PageSize)
		if err != nil {
			return
		}
		c.window.AppendNewer(convID, page, len(page) == config.PageSize)
		c.notify(threadChanged(convID))
	})
}

// sync refreshes from the phone on Ready (ADR §11.5): the list, then the open
// thread. onReady then drains the outbox and prefetches.
func (c *Controller) sync() {
	ctx, cancel := c.requestCtx(config.RequestTimeout)
	convs, err := c.messenger.ListConversations(ctx, config.SyncConversations)
	cancel()
	if err == nil && len(convs) > 0 {
		_ = c.cache().UpsertConversations(convs)
		c.window.UpsertConversations(slices.Clone(convs))
		c.dropAgreedOverrides(convs)
		c.notify(listChanged)
	}
	if open := c.openConversation(); open != "" && c.window.Loaded(open) {
		c.fetchNewest(open)
	}
}
