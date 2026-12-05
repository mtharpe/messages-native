package gmclient

import (
	"strings"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

// Ranges of gmproto.MessageStatusType values (as the bridge reads them).
const (
	outgoingStatusMin  = 1
	incomingStatusMin  = 100
	tombstoneStatusMin = 200
	tombstoneStatusMax = 300
)

// messageKind says what a converted message is.
type messageKind int

const (
	kindMessage messageKind = iota // a message to show
	kindDeleted                    // the phone deleted it
	kindSkip                       // nothing to show (tombstone, empty)
)

// convertConversation maps a conversation. It never panics on missing fields
// (R-IN-4); ok is false when the conversation has no ID.
func convertConversation(conv *gmproto.Conversation) (domain.Conversation, bool) {
	if conv.GetConversationID() == "" {
		return domain.Conversation{}, false
	}
	out := domain.Conversation{
		ID:           conv.GetConversationID(),
		Name:         conv.GetName(),
		IsGroup:      conv.GetIsGroupChat(),
		LastActivity: microsToTime(conv.GetLastMessageTimestamp()),
		Preview:      conv.GetLatestMessage().GetDisplayContent(),
		Unread:       conv.GetUnread(),
		Pinned:       conv.GetPinned(), // the phone's pin; libgm cannot change it
	}
	for _, p := range conv.GetParticipants() {
		if participant, ok := convertParticipant(p); ok {
			out.Participants = append(out.Participants, participant)
		}
	}
	return out, true
}

func convertParticipant(p *gmproto.Participant) (domain.Participant, bool) {
	id := p.GetID().GetParticipantID()
	if id == "" {
		return domain.Participant{}, false
	}
	return domain.Participant{
		ID: id, Name: participantName(p), IsMe: p.GetIsMe(),
		HasContact: p.GetContactID() != "", // a photo may exist (§13.1)
	}, true
}

func participantName(p *gmproto.Participant) string {
	for _, name := range []string{p.GetFullName(), p.GetFirstName(), p.GetFormattedNumber()} {
		if name != "" {
			return name
		}
	}
	return ""
}

// convertMessage maps a message. senderName resolves a participant ID to a
// display name when the message does not carry its sender.
func convertMessage(msg *gmproto.Message, senderName func(convID, participantID string) string) (domain.Message, messageKind) {
	if msg.GetMessageID() == "" || msg.GetConversationID() == "" {
		return domain.Message{}, kindSkip
	}
	status := msg.GetMessageStatus().GetStatus()
	if isDeletedStatus(status) {
		return domain.Message{ID: msg.GetMessageID(), ConvID: msg.GetConversationID()}, kindDeleted
	}
	if int32(status) >= tombstoneStatusMin && int32(status) < tombstoneStatusMax {
		return domain.Message{}, kindSkip
	}
	text := messageText(msg)
	if text == "" {
		return domain.Message{}, kindSkip
	}
	fromMe := int32(status) >= outgoingStatusMin && int32(status) < incomingStatusMin
	out := domain.Message{
		ID:        msg.GetMessageID(),
		TmpID:     msg.GetTmpID(),
		ConvID:    msg.GetConversationID(),
		SenderID:  msg.GetParticipantID(),
		Text:      text,
		Timestamp: microsToTime(msg.GetTimestamp()),
		FromMe:    fromMe,
		Status:    convertStatus(status),
	}
	if !fromMe {
		out.SenderName = participantName(msg.GetSenderParticipant())
		if out.SenderName == "" && senderName != nil {
			out.SenderName = senderName(out.ConvID, out.SenderID)
		}
	}
	return out, kindMessage
}

func isDeletedStatus(status gmproto.MessageStatusType) bool {
	return status == gmproto.MessageStatusType_MESSAGE_DELETED ||
		status == gmproto.MessageStatusType_OUTGOING_DELETED
}

// messageText joins the text parts; media becomes a placeholder (v1 shows
// no media).
func messageText(msg *gmproto.Message) string {
	var parts []string
	hasMedia := false
	for _, info := range msg.GetMessageInfo() {
		if text := info.GetMessageContent().GetContent(); text != "" {
			parts = append(parts, text)
		}
		if info.GetMediaContent() != nil {
			hasMedia = true
		}
	}
	if len(parts) == 0 && hasMedia {
		return mediaPlaceholder
	}
	return strings.Join(parts, "\n")
}

// convertStatus maps the phone's status to the four domain statuses.
func convertStatus(status gmproto.MessageStatusType) domain.MessageStatus {
	switch status {
	case gmproto.MessageStatusType_OUTGOING_COMPLETE,
		gmproto.MessageStatusType_OUTGOING_NOT_DELIVERED_YET,
		gmproto.MessageStatusType_OUTGOING_REVOCATION_PENDING:
		return domain.StatusSent
	case gmproto.MessageStatusType_OUTGOING_DELIVERED,
		gmproto.MessageStatusType_OUTGOING_DISPLAYED:
		return domain.StatusDelivered
	case gmproto.MessageStatusType_OUTGOING_DRAFT,
		gmproto.MessageStatusType_OUTGOING_YET_TO_SEND,
		gmproto.MessageStatusType_OUTGOING_SENDING,
		gmproto.MessageStatusType_OUTGOING_RESENDING,
		gmproto.MessageStatusType_OUTGOING_AWAITING_RETRY,
		gmproto.MessageStatusType_OUTGOING_SEND_AFTER_PROCESSING,
		gmproto.MessageStatusType_OUTGOING_SCHEDULED,
		gmproto.MessageStatusType_OUTGOING_VALIDATING:
		return domain.StatusSending
	}
	switch value := int32(status); {
	case value >= outgoingStatusMin && value < incomingStatusMin:
		return domain.StatusFailed // every other outgoing status is a failure kind
	default:
		return domain.StatusDelivered // incoming
	}
}

// cursorFor turns a paging reference into libgm's cursor (milliseconds).
func cursorFor(ref *domain.MessageRef) *gmproto.Cursor {
	if ref == nil {
		return nil
	}
	return &gmproto.Cursor{LastItemID: ref.ID, LastItemTimestamp: ref.Timestamp.UnixMilli()}
}

// microsToTime converts libgm's microsecond timestamps; 0 stays the zero time.
func microsToTime(micros int64) time.Time {
	if micros == 0 {
		return time.Time{}
	}
	return time.UnixMicro(micros)
}
