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
	// AvatarChanged: re-read Avatar(Change.ConvID); refresh the cell only if
	// it is still visible.
	AvatarChanged
)

// Change tells a Listener what to re-read.
type Change struct {
	Kind   ChangeKind
	ConvID string // set for ThreadChanged and AvatarChanged
}

// Listener receives changes. It may run on any goroutine and must not block.
type Listener func(Change)
