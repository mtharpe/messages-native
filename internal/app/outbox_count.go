package app

// The pending outbox set mirrors the cache's outbox by tmp ID, so
// PendingOutbox is a RAM snapshot that never touches the disk.

// PendingOutbox implements view.Backend.
func (c *Controller) PendingOutbox() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

// loadPending fills the set from the cache at startup and after a wipe.
func (c *Controller) loadPending() {
	items, err := c.cache().Outbox()
	c.mu.Lock()
	c.pending = map[string]bool{}
	if err == nil {
		for _, it := range items {
			c.pending[it.TmpID] = true
		}
	}
	c.mu.Unlock()
}

func (c *Controller) addPending(tmpID string) {
	c.mu.Lock()
	c.pending[tmpID] = true
	c.mu.Unlock()
}

// removeOutbox drops an item from the cache's outbox and from the set.
func (c *Controller) removeOutbox(tmpID string) {
	_ = c.cache().RemoveOutbox(tmpID)
	c.mu.Lock()
	delete(c.pending, tmpID)
	c.mu.Unlock()
}
