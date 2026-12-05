package fake

import (
	"strconv"
	"time"

	"messages-native/internal/domain"
)

// meID is the participant ID of the local user in seeded data.
const meID = "me"

type seedMessage struct {
	fromMe bool
	text   string
	ago    time.Duration
}

type seedConversation struct {
	id, name  string
	contactID string
	isGroup   bool
	messages  []seedMessage
}

// Fictional content only: never put real names or numbers here.
var seedData = []seedConversation{
	{id: "conv-1", name: "Alex Example", contactID: "contact-1", messages: []seedMessage{
		{false, "Are we still on for lunch?", 50 * time.Minute},
		{true, "Yes, 12:30 at the usual place.", 45 * time.Minute},
		{false, "Perfect, see you there.", 40 * time.Minute},
	}},
	{id: "conv-2", name: "Sam Sample", contactID: "contact-2", messages: []seedMessage{
		{false, "Did the package arrive?", 3 * time.Hour},
		{true, "It did, thanks!", 2 * time.Hour},
	}},
	{id: "conv-3", name: "Book club", contactID: "contact-3", isGroup: true, messages: []seedMessage{
		{false, "Next meeting is Thursday.", 26 * time.Hour},
		{false, "I'll bring snacks.", 25 * time.Hour},
		{true, "Count me in.", 24 * time.Hour},
	}},
}

// seed builds the initial conversations and messages relative to now.
func seed(now time.Time) (map[string]*domain.Conversation, map[string][]domain.Message) {
	conversations := make(map[string]*domain.Conversation, len(seedData))
	messages := make(map[string][]domain.Message, len(seedData))
	for _, sc := range seedData {
		contact := domain.Participant{ID: sc.contactID, Name: sc.name, HasContact: !sc.isGroup}
		conv := &domain.Conversation{
			ID:           sc.id,
			Name:         sc.name,
			Participants: []domain.Participant{{ID: meID, IsMe: true}, contact},
			IsGroup:      sc.isGroup,
		}
		for i, sm := range sc.messages {
			msg := domain.Message{
				ID:        sc.id + "-msg-" + strconv.Itoa(i+1),
				ConvID:    sc.id,
				Text:      sm.text,
				Timestamp: now.Add(-sm.ago),
				FromMe:    sm.fromMe,
				Status:    domain.StatusDelivered,
			}
			if sm.fromMe {
				msg.SenderID = meID
			} else {
				msg.SenderID, msg.SenderName = contact.ID, contact.Name
			}
			messages[sc.id] = append(messages[sc.id], msg)
			conv.LastActivity, conv.Preview = msg.Timestamp, msg.Text
		}
		conversations[sc.id] = conv
	}
	return conversations, messages
}
