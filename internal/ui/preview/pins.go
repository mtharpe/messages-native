package preview

import (
	"fmt"
	"slices"
	"time"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// extraNames are fictional contacts for ExtraConversations: never real data.
var extraNames = []string{
	"Robin Example", "Casey Sample", "Morgan Test", "Taylor Demo",
	"Jamie Placeholder", "Riley Fictional", "Drew Mockup", "Quinn Preview",
}

// extraSpacing spaces the fictional conversations' last activity.
const extraSpacing = 5 * time.Hour

// addExtraConversationsLocked adds the fictional conversations once.
func (b *Backend) addExtraConversationsLocked() {
	if b.opts.ExtraConversations <= 0 || b.extrasAdded {
		return
	}
	b.extrasAdded = true
	now := b.opts.Now()
	for i := range b.opts.ExtraConversations {
		name := extraNames[i%len(extraNames)]
		b.upsertConvLocked(domain.Conversation{
			ID:           fmt.Sprintf("extra-%d", i+1),
			Name:         name,
			Preview:      "See you soon",
			LastActivity: now.Add(-time.Duration(i+2) * extraSpacing),
			Unread:       i%2 == 0,
			Participants: []domain.Participant{{ID: "me", IsMe: true}, {ID: fmt.Sprintf("extra-contact-%d", i+1), Name: name}},
		})
	}
}

// choosePinsLocked marks the first pinCount conversations as pinned on the
// phone (the preview's stand-in for the phone's flag).
func (b *Backend) choosePinsLocked() {
	b.phonePins = map[string]bool{}
	for i := 0; i < b.pinCount && i < len(b.convs); i++ {
		b.phonePins[b.convs[i].ID] = true
	}
}

// Pinned implements view.Backend, merged like the Controller (ADR §12):
// phone pins minus local unpins in list order, then local pins by time.
func (b *Backend) Pinned() []domain.Conversation {
	b.mu.Lock()
	defer b.mu.Unlock()
	var phone, local []domain.Conversation
	for _, c := range b.convs {
		pin, has := b.localPins[c.ID]
		switch {
		case b.phonePins[c.ID] && !(has && !pin):
			phone = append(phone, c)
		case !b.phonePins[c.ID] && has && pin:
			local = append(local, c)
		}
	}
	slices.SortStableFunc(local, func(x, y domain.Conversation) int {
		return b.localPinSeq[x.ID] - b.localPinSeq[y.ID]
	})
	out := append(phone, local...)
	return out[:min(len(out), config.MaxPinned)]
}

// IsLocalPin implements view.Backend.
func (b *Backend) IsLocalPin(convID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	pin, has := b.localPins[convID]
	return has && pin
}

// SetPinned implements view.Backend: a local override, dropped when it
// matches the phone.
func (b *Backend) SetPinned(convID string, pinned bool) {
	b.mu.Lock()
	if pinned == b.phonePins[convID] {
		delete(b.localPins, convID)
	} else {
		b.localPins[convID] = pinned
		b.nextPinSeq++
		b.localPinSeq[convID] = b.nextPinSeq
	}
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ConversationsChanged})
}

// SetPinCount re-pins the first n conversations (preview menu, screenshots).
func (b *Backend) SetPinCount(n int) {
	b.mu.Lock()
	b.pinCount = n
	b.choosePinsLocked()
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.ConversationsChanged})
}
