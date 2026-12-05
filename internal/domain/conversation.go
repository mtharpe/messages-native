package domain

import "time"

// Participant is a member of a conversation.
type Participant struct {
	ID   string
	Name string
	IsMe bool
	// HasContact: the phone reports a contact for this participant, so a
	// photo may exist (docs/architecture.md §13.1). Only these are asked for.
	HasContact bool
}

// Conversation is one thread. LastActivity orders the conversation list.
type Conversation struct {
	ID           string
	Name         string
	Participants []Participant
	IsGroup      bool
	LastActivity time.Time
	// Preview is the text of the latest message, for the conversation list.
	Preview string
	Unread  bool
	// Pinned mirrors the phone's pin (read-only: libgm cannot change it).
	// Desktop pins are local overrides kept by the app (ADR §12).
	Pinned bool
}
