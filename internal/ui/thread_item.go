package ui

import "messages-native/internal/domain"

// itemKind is what a thread list row shows.
type itemKind int

const (
	itemMessage itemKind = iota
	itemLoadOlder
	itemLoadNewer
)

// threadItem is one row of the thread list.
type threadItem struct {
	kind       itemKind
	msg        domain.Message
	showSender bool // incoming message in a group conversation
}

// needsUser reports our message waiting for the user's Resend or Delete.
func needsUser(m domain.Message) bool {
	return m.FromMe && (m.Status == domain.StatusFailed || m.Status == domain.StatusUnconfirmed)
}

// key identifies a message across status changes (see messageKey).
func (it threadItem) key() string {
	if it.kind != itemMessage {
		return ""
	}
	return messageKey(it.msg)
}

// messageKey prefers our tmp ID: it exists from the first optimistic
// message, while the phone's ID only arrives once sent, so a row keeps its
// identity through Queued -> Sending -> Sent -> Delivered.
func messageKey(m domain.Message) string {
	if m.TmpID != "" {
		return m.TmpID
	}
	return m.ID
}

// buildItems turns a window into rows, with loading rows at the ends. Text
// from the phone is cleaned once here, not on every measure or redraw.
func buildItems(msgs []domain.Message, hasOlder, hasNewer, isGroup bool) []threadItem {
	items := make([]threadItem, 0, len(msgs)+2)
	if hasOlder {
		items = append(items, threadItem{kind: itemLoadOlder})
	}
	for _, m := range msgs {
		m.Text, m.SenderName = cleanBody(m.Text), cleanLine(m.SenderName)
		items = append(items, threadItem{kind: itemMessage, msg: m, showSender: isGroup && !m.FromMe})
	}
	if hasNewer {
		items = append(items, threadItem{kind: itemLoadNewer})
	}
	return items
}

// statusLine is the text under a bubble: time, plus our message's status.
func statusLine(m domain.Message, when string) string {
	if !m.FromMe {
		return when
	}
	switch m.Status {
	case domain.StatusSending:
		return statusTextSending
	case domain.StatusQueued:
		return statusTextQueued
	case domain.StatusFailed:
		return statusTextFailed
	case domain.StatusUnconfirmed:
		return statusTextUnsure
	case domain.StatusSent:
		return when + " · " + statusTextSent
	case domain.StatusDelivered:
		return when + " · " + statusTextRead
	default:
		return when
	}
}
