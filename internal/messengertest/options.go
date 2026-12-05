package messengertest

import "messages-native/internal/domain"

// Option changes how Run treats the backend under test.
type Option func(*config)

type config struct {
	live        bool
	sendConvID  string
	gaiaCookies func() domain.GoogleCookies
	thumbPhone  func(m domain.Messenger, answer map[string][]byte)
}

// Live marks a real backend (gmclient with a phone). The send tests then
// run only when SendTo names a conversation, so the suite never texts a
// real person by picking "the most recent conversation".
func Live() Option { return func(c *config) { c.live = true } }

// SendTo names the conversation the send tests write to. Against a live
// backend, use a thread with your own throwaway number (e.g. GM_LIVE_CONV_ID).
func SendTo(convID string) Option { return func(c *config) { c.sendConvID = convID } }

// GaiaCookies supplies the cookies the Google-account pairing tests paste.
// Against a live backend they are real account cookies: build them from a
// paste at run time, never from a file or a fixture (R-GA-1). Without it, a
// live run skips those tests.
func GaiaCookies(cookies func() domain.GoogleCookies) Option {
	return func(c *config) { c.gaiaCookies = cookies }
}

// ThumbnailPhone lets the suite script the phone's raw contact-photo answer
// for m (HostileThumbnails, unrequested IDs included). Offline backends only;
// without it the hostile-answer test is skipped.
func ThumbnailPhone(set func(m domain.Messenger, answer map[string][]byte)) Option {
	return func(c *config) { c.thumbPhone = set }
}

func newConfig(opts []Option) config {
	var c config
	for _, opt := range opts {
		opt(&c)
	}
	return c
}
