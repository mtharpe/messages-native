package app

import (
	"slices"

	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Pins (docs/architecture.md §12). The phone's pin is the source of truth and
// is read-only; a desktop pin or unpin is a local override in the sealed
// cache. Effective pin = (phone pinned AND not unpinned locally) OR pinned
// locally. The header shows at most config.MaxPinned: phone pins first, in
// list order, then local pins by pin time.

// Pinned returns the pinned header, merged and ordered (≤ config.MaxPinned).
// A snapshot from RAM: it never touches the disk or the network.
func (c *Controller) Pinned() []domain.Conversation {
	convs := c.window.Conversations()
	c.mu.Lock()
	overrides := make(map[string]cache.PinOverride, len(c.pins))
	for id, o := range c.pins {
		overrides[id] = o
	}
	c.mu.Unlock()

	var phone, local []domain.Conversation
	for _, conv := range convs {
		o, has := overrides[conv.ID]
		switch {
		case conv.Pinned && !(has && o.State == cache.UnpinLocal):
			phone = append(phone, conv)
		case !conv.Pinned && has && o.State == cache.PinLocal:
			local = append(local, conv)
		}
	}
	slices.SortStableFunc(local, func(a, b domain.Conversation) int {
		return overrides[a.ID].At.Compare(overrides[b.ID].At)
	})
	out := append(phone, local...)
	return out[:min(len(out), config.MaxPinned)]
}

// IsLocalPin reports whether convID is pinned on this computer only (the
// context menu says "Pinned on this computer only").
func (c *Controller) IsLocalPin(convID string) bool {
	c.mu.Lock()
	o, has := c.pins[convID]
	c.mu.Unlock()
	return has && o.State == cache.PinLocal
}

// SetPinned pins or unpins on this computer (fire and forget). Asking for the
// phone's own state removes the override instead of storing a redundant one.
func (c *Controller) SetPinned(convID string, pinned bool) {
	if convID == "" {
		return
	}
	c.goWork(func() {
		conv, ok := c.window.Conversation(convID)
		if !ok {
			return
		}
		state := cache.PinInherit
		switch {
		case pinned && !conv.Pinned:
			state = cache.PinLocal
		case !pinned && conv.Pinned:
			state = cache.UnpinLocal
		}
		c.setOverride(convID, state)
		c.notify(listChanged)
	})
}

// setOverride writes an override to the cache and to the RAM copy.
func (c *Controller) setOverride(convID string, state cache.PinState) {
	now := c.deps.Now()
	if err := c.cache().SetPinOverride(convID, state, now); err != nil {
		return
	}
	c.mu.Lock()
	if state == cache.PinInherit {
		delete(c.pins, convID)
	} else {
		c.pins[convID] = cache.PinOverride{ConvID: convID, State: state, At: now}
	}
	c.mu.Unlock()
}

// dropAgreedOverrides removes overrides that the phone's state now matches
// (the user pinned it on the phone too, say), back to inherit (ADR §12).
func (c *Controller) dropAgreedOverrides(convs []domain.Conversation) {
	for _, conv := range convs {
		c.mu.Lock()
		o, has := c.pins[conv.ID]
		c.mu.Unlock()
		if has && (o.State == cache.PinLocal) == conv.Pinned {
			c.setOverride(conv.ID, cache.PinInherit)
		}
	}
}

// loadPins refreshes the RAM copy from the current cache (start, wipe, swap).
func (c *Controller) loadPins() {
	overrides, err := c.cache().PinOverrides()
	pins := map[string]cache.PinOverride{}
	if err == nil {
		for _, o := range overrides {
			pins[o.ConvID] = o
		}
	}
	c.mu.Lock()
	c.pins = pins
	c.mu.Unlock()
}
