package cache

import (
	"fmt"

	"messages-native/internal/domain"
)

func invalid(what string) error { return fmt.Errorf("cache: %w: %s", domain.ErrInvalidArgument, what) }

func checkID(what, id string) error {
	if id == "" {
		return invalid("empty " + what)
	}
	return nil
}

func checkLimit(limit int) error {
	if limit <= 0 {
		return invalid("limit must be positive")
	}
	return nil
}

// checkPage validates a thread page request; the cursor needs an ID.
func checkPage(convID string, cursor *domain.MessageRef, required bool, limit int) error {
	if err := checkID("conversation ID", convID); err != nil {
		return err
	}
	if err := checkLimit(limit); err != nil {
		return err
	}
	if cursor == nil {
		if required {
			return invalid("missing cursor")
		}
		return nil
	}
	return checkID("cursor message ID", cursor.ID)
}

func checkConversations(convs []domain.Conversation) error {
	for _, c := range convs {
		if err := checkID("conversation ID", c.ID); err != nil {
			return err
		}
	}
	return nil
}

// checkMessages validates a batch and returns copies with ConvID filled in.
func checkMessages(convID string, msgs []domain.Message) ([]domain.Message, error) {
	if err := checkID("conversation ID", convID); err != nil {
		return nil, err
	}
	out := make([]domain.Message, len(msgs))
	for i, m := range msgs {
		if err := checkID("message ID", m.ID); err != nil {
			return nil, err
		}
		if m.ConvID != "" && m.ConvID != convID {
			return nil, invalid("message belongs to another conversation")
		}
		m.ConvID = convID
		out[i] = m
	}
	return out, nil
}

func checkOutboxItem(item domain.OutboxItem) error {
	for what, v := range map[string]string{"outbox ID": item.ID, "conversation ID": item.ConvID, "tmp ID": item.TmpID} {
		if err := checkID(what, v); err != nil {
			return err
		}
	}
	return nil
}
