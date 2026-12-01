package app

import (
	"errors"

	"messages-native/internal/app/view"
	"messages-native/internal/session"
)

// saveSession re-saves the session after pairing and every token refresh
// (R-KC-4). A keyring that cannot be used means "this run only" (R-KC-2);
// any other failure shows "session will not survive restart". Neither is
// hidden, and neither deletes anything.
func (c *Controller) saveSession() {
	c.saveMu.Lock() // one save at a time; each reads the latest blob
	defer c.saveMu.Unlock()
	c.mu.Lock()
	changeSeq := c.sessionChangeSeq
	c.mu.Unlock()
	blob, err := c.messenger.SessionBlob()
	if err != nil {
		return // unpaired again in the meantime: nothing to save
	}
	err = c.deps.Sessions.Save(blob)
	clear(blob) // best effort, R-PR-2
	if err == nil {
		c.mu.Lock()
		c.savedSessionSeq = max(c.savedSessionSeq, changeSeq)
		c.mu.Unlock()
	}
	unavailable := errors.Is(err, session.ErrUnavailable)
	c.setBanner(view.BannerSessionNotSaved, unavailable)
	c.setBanner(view.BannerSessionSaveFailed, err != nil && !unavailable)
}

// deleteSession removes the saved session, retrying once. A failure is never
// ignored: a session left in the keychain would auto-connect at the next
// launch although the user logged out (R-KC-5), so a banner tells them.
// Success clears the banner, so "Log out" again is the retry.
func (c *Controller) deleteSession() {
	c.saveMu.Lock() // never interleave with a save
	defer c.saveMu.Unlock()
	err := c.deps.Sessions.Delete()
	if err != nil {
		err = c.deps.Sessions.Delete()
	}
	c.setBanner(view.BannerSessionDeleteFailed, err != nil)
}
