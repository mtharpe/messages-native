package messengertest

// Option changes how Run treats the backend under test.
type Option func(*config)

type config struct {
	live       bool
	sendConvID string
}

// Live marks a real backend (gmclient with a phone). The send tests then
// run only when SendTo names a conversation, so the suite never texts a
// real person by picking "the most recent conversation".
func Live() Option { return func(c *config) { c.live = true } }

// SendTo names the conversation the send tests write to. Against a live
// backend, use a thread with your own throwaway number (e.g. GM_LIVE_CONV_ID).
func SendTo(convID string) Option { return func(c *config) { c.sendConvID = convID } }

func newConfig(opts []Option) config {
	var c config
	for _, opt := range opts {
		opt(&c)
	}
	return c
}
