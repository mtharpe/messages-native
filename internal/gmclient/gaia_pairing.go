package gmclient

import (
	"context"
	"fmt"
	"maps"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// StartGaiaPairing pairs through the Google account with the pasted cookies
// (docs/architecture.md §14.2). It keeps its own copy of the cookies, inside
// the protocol instance only (R-GA-1). The first request, FetchConfig, is the
// first network use (R-CO-1). One emoji per call: a retry is a new call.
func (c *Client) StartGaiaPairing(ctx context.Context, cookies domain.GoogleCookies) (<-chan domain.PairingUpdate, error) {
	if cookies.Len() == 0 {
		return nil, fmt.Errorf("%w: no cookies", domain.ErrInvalidArgument)
	}
	c.mu.Lock()
	if err := c.guard(ctx); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if c.pairing != nil || c.connected || c.connecting {
		c.mu.Unlock()
		return nil, fmt.Errorf("%w: pairing or connection in progress", domain.ErrInvalidArgument)
	}
	c.generation++
	ref := &protoRef{}
	proto, err := c.newProto(nil, c.handlerFor(c.generation, ref), c.libgmLog)
	if err != nil {
		c.mu.Unlock()
		return nil, wrapErr(err)
	}
	ref.set(proto)
	proto.SetCookies(maps.Clone(cookies.Reveal()))
	runCtx, cancel := context.WithCancel(ctx)
	run := &pairingRun{paired: make(chan struct{}, 1), cancel: cancel}
	c.pairing, c.proto, c.state = run, proto, domain.StatePairing
	c.workers.Add(1)
	c.mu.Unlock()

	updates := make(chan domain.PairingUpdate, gaiaUpdateBuffer)
	c.emit(domain.ConnStateChanged{State: domain.StatePairing})
	go c.runGaiaPairing(runCtx, proto, run, updates)
	return updates, nil
}

func (c *Client) runGaiaPairing(ctx context.Context, proto protocol, run *pairingRun, updates chan<- domain.PairingUpdate) {
	defer c.workers.Done()
	defer close(updates)
	defer run.cancel()

	err := c.gaiaHandshake(ctx, proto, updates)
	proto.Disconnect() // libgm stops writing AuthData before it is marshalled
	if err == nil {
		c.finishPairing(proto, run, updates)
		return
	}
	if c.isClosed() {
		err = domain.ErrClosed
	}
	c.failPairing(run, updates, err)
}

// gaiaHandshake runs FetchConfig, StartGaiaPairing (emoji) and
// FinishGaiaPairing (the tap). Errors come back mapped to the port's errors.
func (c *Client) gaiaHandshake(ctx context.Context, proto protocol, updates chan<- domain.PairingUpdate) error {
	configCtx, cancelConfig := context.WithTimeout(ctx, config.GaiaConfigTimeout)
	err := proto.FetchConfig(configCtx)
	cancelConfig()
	if err != nil {
		return c.gaiaError(ctx, stageConfig, err)
	}
	// The long poll the pairing needs ends with ctx (the run).
	emoji, pending, err := proto.StartGaiaPairing(ctx, ctx)
	if err != nil {
		return c.gaiaError(ctx, stageStart, err)
	}
	if !validEmoji(emoji) {
		return fmt.Errorf("%w (unexpected pairing emoji)", domain.ErrProtocol)
	}
	updates <- domain.PairingUpdate{Step: domain.PairingEmoji, Emoji: emoji}
	confirmCtx, cancelConfirm := context.WithTimeout(ctx, config.GaiaConfirmTimeout)
	defer cancelConfirm()
	if err := proto.FinishGaiaPairing(confirmCtx, pending); err != nil {
		return c.gaiaError(ctx, stageFinish, err)
	}
	return nil
}

// gaiaError maps and logs a pairing error by class only.
func (c *Client) gaiaError(ctx context.Context, stage gaiaStage, err error) error {
	if ctx.Err() != nil { // the caller cancelled: not a pairing failure
		return ctx.Err()
	}
	mapped, codes := mapGaiaError(stage, err)
	event := c.log.Info().Str("stage", string(stage)).Str("class", string(classify(err)))
	if codes != "" {
		event = event.Str("codes", codes)
	}
	event.Msg("google account pairing step failed")
	return mapped
}

// validEmoji: short, with no ASCII, control or bidi/format characters (R-GA-9).
// It refuses ASCII-based emoji (keycaps like 1️⃣, #️⃣) and ©/®: libgm
// v0.2611.0's pairing lists (pair_google.go) contain none; re-check on upgrade. libgm's
// lists hold single emoji and ZWJ sequences.
func validEmoji(emoji string) bool {
	runes := 0
	for _, r := range emoji {
		runes++
		if r < minEmojiRune || runes > maxEmojiRunes || (r > zeroWidthJoiner && r <= lastFormatRune) {
			return false
		}
	}
	return runes > 0
}

// minEmojiRune: every emoji code point and joiner is at or above U+200D (ZWJ).
// U+200E..U+206F (direction marks, line and paragraph separators, bidi
// overrides, invisible operators) are never part of an emoji.
const (
	minEmojiRune    = 0x200D
	zeroWidthJoiner = 0x200D
	lastFormatRune  = 0x206F
)
