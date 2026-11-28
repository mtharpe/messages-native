package gmclient

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

// SendText sends text under the caller's tmpID. The participant and SIM are
// resolved from the conversation and Settings events. Status changes and the
// echo arrive as events carrying tmpID, possibly before SendText returns.
func (c *Client) SendText(ctx context.Context, convID, tmpID, text string) error {
	proto, err := c.liveProtocol(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: empty text", domain.ErrInvalidArgument)
	}
	if !domain.ValidTmpID(tmpID) {
		return fmt.Errorf("%w: malformed tmpID", domain.ErrInvalidArgument)
	}
	found, err := c.resolveRoute(ctx, proto, convID)
	if err != nil {
		return err
	}

	c.emitStatus(convID, "", tmpID, domain.StatusSending)
	resp, err := proto.SendMessage(ctx, buildSendRequest(convID, tmpID, text, found, c.routing.simFor(found)))
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		// The outcome is unknown: no Failed status, the outbox checks later.
		// Forget the tmp ID, so a resend of the Unconfirmed item starts over.
		c.statuses.forget(tmpID)
		return fmt.Errorf("%w: %w", domain.ErrSendFailed, err)
	case err != nil:
		c.emitStatus(convID, "", tmpID, domain.StatusFailed)
		return fmt.Errorf("%w (%s)", domain.ErrSendFailed, classify(err))
	case resp.GetStatus() != gmproto.SendMessageResponse_SUCCESS:
		c.emitStatus(convID, "", tmpID, domain.StatusFailed)
		return fmt.Errorf("%w (rejected by phone)", domain.ErrSendFailed)
	}
	return nil
}

func (c *Client) emitStatus(convID, messageID, tmpID string, status domain.MessageStatus) {
	if c.statuses.advance(statusKey(tmpID, messageID), status) {
		c.emit(domain.MessageStatusChanged{ConvID: convID, MessageID: messageID, TmpID: tmpID, Status: status})
	}
}

// buildSendRequest builds the request the way the bridge does.
func buildSendRequest(convID, tmpID, text string, found route, sim *gmproto.SIMPayload) *gmproto.SendMessageRequest {
	return &gmproto.SendMessageRequest{
		ConversationID: convID,
		MessagePayload: &gmproto.MessagePayload{
			TmpID:          tmpID,
			TmpID2:         tmpID,
			ConversationID: convID,
			ParticipantID:  found.outgoingID,
			MessagePayloadContent: &gmproto.MessagePayloadContent{
				MessageContent: &gmproto.MessageContent{Content: text},
			},
		},
		SIMPayload: sim,
		TmpID:      tmpID,
	}
}
