package preview

import (
	"fmt"
	"time"

	"messages-native/internal/domain"
)

// syntheticSpacing is the gap between generated history messages.
const syntheticSpacing = 7 * time.Minute

// syntheticHistory returns n fictional messages, oldest first, all older
// than before. They alternate between the contact and us.
func syntheticHistory(convID string, n int, before time.Time) []domain.Message {
	out := make([]domain.Message, 0, n)
	for i := range n {
		fromMe := i%3 == 1
		msg := domain.Message{
			ID:        fmt.Sprintf("%s-hist-%d", convID, i),
			ConvID:    convID,
			Text:      fmt.Sprintf("Older message %d of %d", i+1, n),
			Timestamp: before.Add(-time.Duration(n-i) * syntheticSpacing),
			FromMe:    fromMe,
			Status:    domain.StatusDelivered,
		}
		if !fromMe {
			msg.SenderName = "Contact"
		}
		out = append(out, msg)
	}
	return out
}
