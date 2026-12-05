package app

import (
	"slices"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// setState records a connection state and tells the UI.
func (c *Controller) setState(state domain.ConnState, cause domain.ConnCause) {
	c.mu.Lock()
	c.status.State, c.status.Cause = state, cause
	c.mu.Unlock()
	c.notify(statusChanged)
}

func (c *Controller) setPaired(paired bool) {
	c.mu.Lock()
	c.status.Paired = paired
	c.mu.Unlock()
	c.notify(statusChanged)
}

func (c *Controller) isPaired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status.Paired
}

func (c *Controller) isReady() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status.State == domain.StateReady
}

// setBanner turns a banner on or off.
func (c *Controller) setBanner(b view.Banner, on bool) {
	c.mu.Lock()
	changed := c.setBannerLocked(b, on)
	c.mu.Unlock()
	if changed {
		c.notify(statusChanged)
	}
}

// setBannerLocked turns a banner on or off under c.mu and reports a change;
// the caller notifies after unlocking.
func (c *Controller) setBannerLocked(b view.Banner, on bool) bool {
	has := slices.Contains(c.status.Banners, b)
	switch {
	case on && !has:
		c.status.Banners = append(c.status.Banners, b)
	case !on && has:
		c.status.Banners = slices.DeleteFunc(c.status.Banners, func(x view.Banner) bool { return x == b })
	default:
		return false
	}
	return true
}
