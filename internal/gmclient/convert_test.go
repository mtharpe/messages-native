package gmclient

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

func TestConvertStatus(t *testing.T) {
	cases := map[gmproto.MessageStatusType]domain.MessageStatus{
		gmproto.MessageStatusType_OUTGOING_SENDING:                domain.StatusSending,
		gmproto.MessageStatusType_OUTGOING_YET_TO_SEND:            domain.StatusSending,
		gmproto.MessageStatusType_OUTGOING_COMPLETE:               domain.StatusSent,
		gmproto.MessageStatusType_OUTGOING_DELIVERED:              domain.StatusDelivered,
		gmproto.MessageStatusType_OUTGOING_DISPLAYED:              domain.StatusDelivered,
		gmproto.MessageStatusType_OUTGOING_FAILED_GENERIC:         domain.StatusFailed,
		gmproto.MessageStatusType_OUTGOING_FAILED_TOO_LARGE:       domain.StatusFailed,
		gmproto.MessageStatusType_OUTGOING_CANCELED:               domain.StatusFailed,
		gmproto.MessageStatusType_INCOMING_COMPLETE:               domain.StatusDelivered,
		gmproto.MessageStatusType_INCOMING_YET_TO_MANUAL_DOWNLOAD: domain.StatusDelivered,
	}
	for status, want := range cases {
		if got := convertStatus(status); got != want {
			t.Errorf("%s: got %s, want %s", status, got, want)
		}
	}
}

func TestConvertMessage(t *testing.T) {
	ts := int64(1_790_000_000_123_456)
	base := func(status gmproto.MessageStatusType, infos ...*gmproto.MessageInfo) *gmproto.Message {
		return &gmproto.Message{MessageID: "m1", ConversationID: "c1", ParticipantID: "p1", Timestamp: ts,
			TmpID: "t1", MessageStatus: &gmproto.MessageStatus{Status: status}, MessageInfo: infos}
	}
	text := func(s string) *gmproto.MessageInfo {
		return &gmproto.MessageInfo{Data: &gmproto.MessageInfo_MessageContent{MessageContent: &gmproto.MessageContent{Content: s}}}
	}
	media := &gmproto.MessageInfo{Data: &gmproto.MessageInfo_MediaContent{MediaContent: &gmproto.MediaContent{}}}

	msg, kind := convertMessage(base(gmproto.MessageStatusType_OUTGOING_COMPLETE, text("a"), text("b")), nil)
	if kind != kindMessage || !msg.FromMe || msg.Text != "a\nb" || msg.TmpID != "t1" || msg.Status != domain.StatusSent ||
		!msg.Timestamp.Equal(time.UnixMicro(ts)) {
		t.Fatalf("outgoing: %+v kind %d", msg, kind)
	}
	msg, _ = convertMessage(base(gmproto.MessageStatusType_INCOMING_COMPLETE, text("x")),
		func(convID, participantID string) string { return "Name of " + participantID })
	if msg.FromMe || msg.SenderName != "Name of p1" {
		t.Fatalf("incoming: %+v", msg)
	}
	if msg, _ := convertMessage(base(gmproto.MessageStatusType_INCOMING_COMPLETE, media), nil); msg.Text != mediaPlaceholder {
		t.Fatalf("media placeholder: %q", msg.Text)
	}
	if _, kind := convertMessage(base(gmproto.MessageStatusType_MESSAGE_DELETED), nil); kind != kindDeleted {
		t.Fatal("deleted status not mapped")
	}
	if _, kind := convertMessage(base(gmproto.MessageStatusType(200), text("x")), nil); kind != kindSkip {
		t.Fatal("tombstone not skipped")
	}
	if _, kind := convertMessage(base(gmproto.MessageStatusType_INCOMING_COMPLETE), nil); kind != kindSkip {
		t.Fatal("empty message not skipped")
	}
	if _, kind := convertMessage(&gmproto.Message{}, nil); kind != kindSkip {
		t.Fatal("message without IDs not skipped")
	}
}

func TestConvertConversation(t *testing.T) {
	conv, ok := convertConversation(&gmproto.Conversation{
		ConversationID: "c1", Name: "Group", IsGroupChat: true, Unread: true, LastMessageTimestamp: 5_000_000,
		Participants: []*gmproto.Participant{
			{ID: &gmproto.SmallInfo{ParticipantID: "me"}, IsMe: true},
			{ID: &gmproto.SmallInfo{ParticipantID: "p2"}, FirstName: "First"},
			{ID: nil, FullName: "dropped: no ID"},
		},
	})
	if !ok || conv.ID != "c1" || !conv.IsGroup || !conv.Unread || len(conv.Participants) != 2 ||
		conv.Participants[1].Name != "First" || !conv.LastActivity.Equal(time.UnixMicro(5_000_000)) {
		t.Fatalf("conversation: %+v", conv)
	}
	if pinned, _ := convertConversation(&gmproto.Conversation{ConversationID: "c2", Pinned: true}); !pinned.Pinned {
		t.Fatal("the phone's pin was not mapped")
	}
	if _, ok := convertConversation(nil); ok {
		t.Fatal("nil conversation accepted")
	}
}

func TestCursorFor(t *testing.T) {
	if cursorFor(nil) != nil {
		t.Fatal("nil ref must give the newest page")
	}
	ts := time.UnixMilli(1_790_000_000_123)
	cursor := cursorFor(&domain.MessageRef{ID: "m", Timestamp: ts})
	if cursor.GetLastItemID() != "m" || cursor.GetLastItemTimestamp() != ts.UnixMilli() {
		t.Fatalf("cursor: %+v", cursor)
	}
}

// R-IN-4: conversion never panics on arbitrary (malformed) protobufs.
func FuzzConvert(f *testing.F) {
	seed, _ := proto.Marshal(&gmproto.Message{MessageID: "m", ConversationID: "c",
		MessageStatus: &gmproto.MessageStatus{Status: gmproto.MessageStatusType_INCOMING_COMPLETE}})
	f.Add(seed)
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		var msg gmproto.Message
		if proto.Unmarshal(data, &msg) == nil {
			convertMessage(&msg, func(string, string) string { return "" })
		}
		var conv gmproto.Conversation
		if proto.Unmarshal(data, &conv) == nil {
			convertConversation(&conv)
			newRouting().learnConversation(&conv)
		}
	})
}
