package gmclient

import (
	"context"
	"sync"
	"time"
)

// watchdog recovers from receive stalls (libgm's NoDataReceived), as the
// bridge does: first re-arm the session with SetActiveSession; if the stall
// comes back within watchdogRetryWindow, Reconnect. Data arriving resets it.
type watchdog struct {
	client *Client
	kick   chan struct{}

	mu            sync.Mutex
	lastSetActive time.Time
}

func newWatchdog(c *Client) *watchdog {
	return &watchdog{client: c, kick: make(chan struct{}, 1)}
}

// stalled schedules a recovery step; it never blocks.
func (w *watchdog) stalled() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// dataReceived resets the escalation.
func (w *watchdog) dataReceived() {
	w.mu.Lock()
	w.lastSetActive = time.Time{}
	w.mu.Unlock()
}

func (w *watchdog) loop() {
	defer w.client.workers.Done()
	for {
		select {
		case <-w.client.done:
			return
		case <-w.kick:
			w.recover()
		}
	}
}

func (w *watchdog) recover() {
	c := w.client
	proto, err := c.liveProtocol(c.lifetime)
	if err != nil {
		return
	}
	now := c.timing.now()
	w.mu.Lock()
	escalate := !w.lastSetActive.IsZero() && now.Sub(w.lastSetActive) < watchdogRetryWindow
	if !escalate {
		w.lastSetActive = now
	}
	w.mu.Unlock()

	ctx, cancel := context.WithTimeout(c.lifetime, requestTimeout)
	defer cancel()
	if escalate {
		c.log.Warn().Msg("receive stall persists, reconnecting")
		err = proto.Reconnect(c.lifetime)
	} else {
		c.log.Warn().Msg("receive stall, re-arming the session")
		err = proto.SetActiveSession(ctx)
	}
	if err != nil {
		c.log.Warn().Str("class", string(classify(err))).Msg("stall recovery failed")
	}
}
