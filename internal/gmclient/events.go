package gmclient

import (
	"errors"
	"fmt"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

// dispatchLoop maps queued libgm events to domain events, in order. It makes
// no network request: recovery work goes to the watchdog.
func (c *Client) dispatchLoop() {
	defer c.workers.Done()
	for {
		select {
		case <-c.done:
			return
		case <-c.queue.notify:
		}
		for _, item := range c.queue.drain() {
			c.dispatch(item)
		}
	}
}

func (c *Client) dispatch(item queuedEvent) {
	c.mu.Lock()
	current := item.generation == c.generation
	run := c.pairing
	c.mu.Unlock()
	if !current {
		return // from a disconnected or replaced protocol instance
	}
	if run != nil {
		if _, ok := item.evt.(pairedSignal); ok {
			run.signalPaired()
		}
		return // nothing else matters while pairing
	}
	c.handleEvent(item.evt)
}

func (c *Client) handleEvent(raw any) {
	switch evt := raw.(type) {
	case *libgm.WrappedMessage:
		c.watchdog.dataReceived()
		c.confirmTakeOver()
		c.handleMessage(evt.Message, evt.IsOld)
	case *gmproto.Conversation:
		c.watchdog.dataReceived()
		c.confirmTakeOver()
		c.routing.learnConversation(evt)
		if conv, ok := convertConversation(evt); ok {
			c.emit(domain.ConversationUpdated{Conversation: conv})
		}
	case *gmproto.Settings:
		c.routing.learnSettings(evt)
	case *gmproto.UserAlertEvent:
		c.handleAlert(evt.GetAlertType())
	case sessionSnapshot:
		c.refreshSession(evt)
	case *events.PhoneNotResponding:
		c.setState(domain.StatePhoneOffline, nil)
	case *events.PhoneRespondingAgain:
		c.recoverTo(domain.StatePhoneOffline)
	case *events.ListenTemporaryError:
		c.setStateCause(domain.StateReconnecting, causeOf(evt.Error), nil)
	case *events.ListenRecovered:
		c.recoverTo(domain.StateReconnecting)
	case *events.PingFailed:
		if errors.Is(evt.Error, events.ErrRequestedEntityNotFound) {
			c.sessionLost()
		} else if evt.ErrorCount > 1 {
			c.setStateCause(domain.StateReconnecting, causeOf(evt.Error), nil)
		}
	case *events.ListenFatalError:
		if isSessionFatal(evt.Error) {
			c.sessionLost()
		} else {
			c.log.Warn().Str("class", string(classify(evt.Error))).Msg("fatal listen error")
			c.setStateCause(domain.StateError, causeOf(evt.Error), fmt.Errorf("%w (%s)", domain.ErrProtocol, classify(evt.Error)))
		}
	case *gmproto.RevokePairData, *events.GaiaLoggedOut:
		c.sessionLost()
	case *events.NoDataReceived, *events.HackySetActiveMayFail:
		c.watchdog.stalled()
	}
}

// handleMessage emits a message, its status change, or its deletion.
func (c *Client) handleMessage(raw *gmproto.Message, isOld bool) {
	msg, kind := convertMessage(raw, c.routing.senderName)
	switch kind {
	case kindDeleted:
		c.emit(domain.MessageDeleted{ConvID: msg.ConvID, MessageID: msg.ID})
	case kindMessage:
		out := []domain.Event{domain.MessageReceived{Message: msg, IsReplay: isOld}}
		if msg.FromMe && c.statuses.advance(statusKey(msg.TmpID, msg.ID), msg.Status) {
			out = append(out, domain.MessageStatusChanged{
				ConvID: msg.ConvID, MessageID: msg.ID, TmpID: msg.TmpID, Status: msg.Status,
			})
		}
		c.emit(out...)
	}
}

// statusKey follows one outgoing message: by tmp ID when this client sent
// it, else by its ID.
func statusKey(tmpID, messageID string) string {
	if tmpID != "" {
		return tmpID
	}
	return messageID
}

// handleAlert maps the phone's session alerts.
func (c *Client) handleAlert(alert gmproto.AlertType) {
	switch alert {
	case gmproto.AlertType_BROWSER_INACTIVE:
		// Another device took the session: pause (§15.2).
		c.displaced(domain.CauseDisplaced)
	case gmproto.AlertType_BROWSER_INACTIVE_FROM_TIMEOUT,
		gmproto.AlertType_BROWSER_INACTIVE_FROM_INACTIVITY:
		// Not a take-over: our own session went idle. Stay active and re-arm
		// it (the watchdog sends SetActiveSession).
		c.watchdog.stalled()
	case gmproto.AlertType_BROWSER_ACTIVE:
		c.watchdog.dataReceived()
		c.confirmTakeOver()
	}
}

// recoverTo returns to Ready if the current state is from.
func (c *Client) recoverTo(from domain.ConnState) {
	c.mu.Lock()
	matches := c.state == from && c.connected
	c.mu.Unlock()
	if matches {
		c.setState(domain.StateReady, nil)
	}
}

// refreshSession keeps the session marshalled at token refresh (in libgm's
// handler, see handlerFor) and tells the app to save it again.
func (c *Client) refreshSession(snapshot sessionSnapshot) {
	if snapshot.err != nil || len(snapshot.data) == 0 {
		c.log.Error().Str("class", string(classify(snapshot.err))).Msg("session refresh not saved")
		return
	}
	c.mu.Lock()
	keep := c.connected
	if keep {
		c.setSession(snapshot.data)
	}
	live, generation := c.proto, c.generation
	c.mu.Unlock()
	if keep {
		// A rotation the snapshot missed is folded in right away.
		if live != nil {
			c.saveRotatedJar(live, generation)
		}
		c.emit(domain.SessionChanged{})
	}
}

// sessionLost handles a pairing that is gone (revoked, keys or credentials
// rejected): drop the session and report Unpaired.
func (c *Client) sessionLost() {
	c.mu.Lock()
	live := c.dropConnection()
	c.setSession(nil)
	c.paused = false
	c.state = domain.StateUnpaired
	c.mu.Unlock()
	if live != nil {
		live.Disconnect()
	}
	c.routing.clear()
	c.log.Warn().Msg("session revoked")
	c.emit(domain.ConnStateChanged{State: domain.StateUnpaired, Cause: domain.CauseAuth, Err: domain.ErrSessionRevoked})
}
