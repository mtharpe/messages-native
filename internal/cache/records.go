package cache

import (
	"encoding/json"
	"time"

	"messages-native/internal/domain"
)

// On-disk plaintext schema (inside the seal). Separate from domain types so a
// domain change cannot silently change the file format. Only conversation
// metadata, message text with status and timestamps, the outbox, local pin
// overrides and our own contact-photo thumbnails (avatar_record.go) are
// stored: never media, the phone's photo bytes, group avatars, drafts, the
// QR code or keys (R-CA-10).

type participantRecord struct {
	ID         string `json:"i"`
	Name       string `json:"n,omitempty"`
	IsMe       bool   `json:"m,omitempty"`
	HasContact bool   `json:"hc,omitempty"` // §13.2: a photo may exist
}

type conversationRecord struct {
	ID           string              `json:"i"`
	Name         string              `json:"n,omitempty"`
	Participants []participantRecord `json:"p,omitempty"`
	IsGroup      bool                `json:"g,omitempty"`
	LastActivity int64               `json:"t"` // Unix nanoseconds
	Preview      string              `json:"v,omitempty"`
	Unread       bool                `json:"u,omitempty"`
	Pinned       bool                `json:"pn,omitempty"`
}

// pinRecord is a local pin override (ADR §12), sealed like everything else.
type pinRecord struct {
	ConvID string `json:"c"`
	Pin    bool   `json:"p"`
	At     int64  `json:"t"` // Unix nanoseconds
}

type messageRecord struct {
	ID         string `json:"i"`
	TmpID      string `json:"x,omitempty"`
	ConvID     string `json:"c"`
	SenderID   string `json:"s,omitempty"`
	SenderName string `json:"sn,omitempty"`
	Text       string `json:"b"`
	Timestamp  int64  `json:"t"` // Unix nanoseconds
	FromMe     bool   `json:"m,omitempty"`
	Status     int    `json:"st"`
}

type outboxRecord struct {
	ID          string `json:"i"`
	ConvID      string `json:"c"`
	Text        string `json:"b"`
	CreatedAt   int64  `json:"t"` // Unix nanoseconds
	Attempts    int    `json:"a,omitempty"`
	TmpID       string `json:"x"`
	PairingHash string `json:"p"`
}

func fromConversation(c domain.Conversation) conversationRecord {
	r := conversationRecord{
		ID: c.ID, Name: c.Name, IsGroup: c.IsGroup, LastActivity: unixNano(c.LastActivity),
		Preview: c.Preview, Unread: c.Unread, Pinned: c.Pinned,
	}
	for _, p := range c.Participants {
		r.Participants = append(r.Participants, participantRecord{ID: p.ID, Name: p.Name, IsMe: p.IsMe, HasContact: p.HasContact})
	}
	return r
}

func (r conversationRecord) domain() domain.Conversation {
	c := domain.Conversation{
		ID: r.ID, Name: r.Name, IsGroup: r.IsGroup, LastActivity: fromUnixNano(r.LastActivity),
		Preview: r.Preview, Unread: r.Unread, Pinned: r.Pinned,
	}
	for _, p := range r.Participants {
		c.Participants = append(c.Participants, domain.Participant{ID: p.ID, Name: p.Name, IsMe: p.IsMe, HasContact: p.HasContact})
	}
	return c
}

func fromMessage(m domain.Message) messageRecord {
	return messageRecord{
		ID: m.ID, TmpID: m.TmpID, ConvID: m.ConvID, SenderID: m.SenderID, SenderName: m.SenderName,
		Text: m.Text, Timestamp: unixNano(m.Timestamp), FromMe: m.FromMe, Status: int(m.Status),
	}
}

func (r messageRecord) domain() domain.Message {
	return domain.Message{
		ID: r.ID, TmpID: r.TmpID, ConvID: r.ConvID, SenderID: r.SenderID, SenderName: r.SenderName,
		Text: r.Text, Timestamp: fromUnixNano(r.Timestamp), FromMe: r.FromMe, Status: domain.MessageStatus(r.Status),
	}
}

func fromOutbox(o domain.OutboxItem) outboxRecord {
	return outboxRecord{
		ID: o.ID, ConvID: o.ConvID, Text: o.Text, CreatedAt: unixNano(o.CreatedAt),
		Attempts: o.Attempts, TmpID: o.TmpID, PairingHash: o.PairingHash,
	}
}

func (r outboxRecord) domain() domain.OutboxItem {
	return domain.OutboxItem{
		ID: r.ID, ConvID: r.ConvID, Text: r.Text, CreatedAt: fromUnixNano(r.CreatedAt),
		Attempts: r.Attempts, TmpID: r.TmpID, PairingHash: r.PairingHash,
	}
}

// unixNano maps the zero time to 0 so it round-trips as the zero time.
func unixNano(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func fromUnixNano(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

func marshal(v any) ([]byte, error) { return json.Marshal(v) }

func unmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
