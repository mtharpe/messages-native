package view

// ChangeKind says which snapshot changed.
type ChangeKind int

const (
	// StatusChanged: re-read Status.
	StatusChanged ChangeKind = iota
	// ConversationsChanged: re-read Conversations.
	ConversationsChanged
	// ThreadChanged: re-read Thread(Change.ConvID).
	ThreadChanged
)

// Change tells a Listener what to re-read.
type Change struct {
	Kind   ChangeKind
	ConvID string // set for ThreadChanged
}

// Listener receives changes. It may run on any goroutine and must not block.
type Listener func(Change)
