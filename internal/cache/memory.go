package cache

import (
	"cmp"
	"crypto/sha256"
	"slices"
	"sync"
	"time"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// memoryStore keeps everything in RAM for this run only: it is the Store used
// when there is no keychain, so nothing ever reaches the disk (R-CA-5).
type memoryStore struct {
	mu       sync.Mutex
	closed   bool
	convs    map[string]domain.Conversation
	messages map[string]map[string]domain.Message // convID -> msgID -> message
	outbox   []domain.OutboxItem
	phone    *[sha256.Size]byte
	writes   int
	limits   caps // eviction caps; tests lower them
	pins     map[string]PinOverride
}

// NewMemory returns an empty in-memory Store.
func NewMemory() Store {
	return &memoryStore{
		convs:    map[string]domain.Conversation{},
		messages: map[string]map[string]domain.Message{},
		limits:   defaultCaps(),
		pins:     map[string]PinOverride{},
	}
}

func (s *memoryStore) lock() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	return nil
}

// wrote counts a write and evicts every CacheEvictEveryWrites writes.
func (s *memoryStore) wrote() {
	s.writes++
	if s.writes%config.CacheEvictEveryWrites == 0 {
		s.evict()
	}
}

func (s *memoryStore) UpsertConversations(convs []domain.Conversation) error {
	if err := checkConversations(convs); err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	for _, c := range convs {
		c.Participants = slices.Clone(c.Participants)
		s.convs[c.ID] = c
	}
	s.wrote()
	return nil
}

func (s *memoryStore) Conversations(limit int) ([]domain.Conversation, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	if err := s.lock(); err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	out := make([]domain.Conversation, 0, len(s.convs))
	for _, c := range s.convs {
		c.Participants = slices.Clone(c.Participants)
		out = append(out, c)
	}
	sortConversations(out)
	return out[:min(limit, len(out))], nil
}

func (s *memoryStore) UpsertMessages(convID string, msgs []domain.Message) error {
	msgs, err := checkMessages(convID, msgs)
	if err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	thread := s.messages[convID]
	if thread == nil {
		thread = map[string]domain.Message{}
		s.messages[convID] = thread
	}
	for _, m := range msgs {
		thread[m.ID] = m
	}
	s.wrote()
	return nil
}

func (s *memoryStore) Messages(convID string, before *domain.MessageRef, limit int) ([]domain.Message, error) {
	if err := checkPage(convID, before, false, limit); err != nil {
		return nil, err
	}
	if err := s.lock(); err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	var out []domain.Message
	for _, m := range s.messages[convID] {
		if before == nil || compareMessages(m.Timestamp, m.ID, before.Timestamp, before.ID) < 0 {
			out = append(out, m)
		}
	}
	sortMessagesNewestFirst(out)
	return out[:min(limit, len(out))], nil
}

func (s *memoryStore) Newer(convID string, after *domain.MessageRef, limit int) ([]domain.Message, error) {
	if err := checkPage(convID, after, true, limit); err != nil {
		return nil, err
	}
	if err := s.lock(); err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	var out []domain.Message
	for _, m := range s.messages[convID] {
		if compareMessages(m.Timestamp, m.ID, after.Timestamp, after.ID) > 0 {
			out = append(out, m)
		}
	}
	sortMessagesNewestFirst(out)
	slices.Reverse(out)
	return out[:min(limit, len(out))], nil
}

func (s *memoryStore) Message(convID, msgID string) (domain.Message, bool, error) {
	if err := checkID("conversation ID", convID); err != nil {
		return domain.Message{}, false, err
	}
	if err := checkID("message ID", msgID); err != nil {
		return domain.Message{}, false, err
	}
	if err := s.lock(); err != nil {
		return domain.Message{}, false, err
	}
	defer s.mu.Unlock()
	m, ok := s.messages[convID][msgID]
	return m, ok, nil
}

func (s *memoryStore) ReplaceTmpID(convID, tmpID, realID string) error {
	for what, v := range map[string]string{"conversation ID": convID, "tmp ID": tmpID, "message ID": realID} {
		if err := checkID(what, v); err != nil {
			return err
		}
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	thread := s.messages[convID]
	m, ok := thread[tmpID]
	if !ok || tmpID == realID {
		return nil
	}
	delete(thread, tmpID)
	if _, exists := thread[realID]; !exists {
		m.ID, m.TmpID = realID, tmpID
		thread[realID] = m
	}
	s.wrote()
	return nil
}

func (s *memoryStore) DeleteMessage(convID, msgID string) error {
	if err := checkID("conversation ID", convID); err != nil {
		return err
	}
	if err := checkID("message ID", msgID); err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	delete(s.messages[convID], msgID)
	s.wrote()
	return nil
}

func (s *memoryStore) EnqueueOutbox(item domain.OutboxItem) error {
	if err := checkOutboxItem(item); err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.outbox, func(o domain.OutboxItem) bool { return o.ID == item.ID }); i >= 0 {
		s.outbox[i] = item
	} else {
		s.outbox = append(s.outbox, item)
	}
	s.wrote()
	return nil
}

func (s *memoryStore) Outbox() ([]domain.OutboxItem, error) {
	if err := s.lock(); err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	return slices.Clone(s.outbox), nil
}

func (s *memoryStore) RemoveOutbox(id string) error {
	if err := checkID("outbox ID", id); err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	s.outbox = slices.DeleteFunc(s.outbox, func(o domain.OutboxItem) bool { return o.ID == id })
	s.wrote()
	return nil
}

func (s *memoryStore) PinOverrides() ([]PinOverride, error) {
	if err := s.lock(); err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	out := make([]PinOverride, 0, len(s.pins))
	for _, p := range s.pins {
		out = append(out, p)
	}
	return out, nil
}

func (s *memoryStore) SetPinOverride(convID string, state PinState, at time.Time) error {
	if err := checkID("conversation ID", convID); err != nil {
		return err
	}
	if state != PinInherit && state != PinLocal && state != UnpinLocal {
		return invalid("pin state")
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if state == PinInherit {
		delete(s.pins, convID)
		return nil
	}
	s.pins[convID] = PinOverride{ConvID: convID, State: state, At: at}
	return nil
}

func (s *memoryStore) BindPhone(phoneDeviceID string) error {
	if err := checkID("phone device ID", phoneDeviceID); err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(phoneDeviceID))
	if s.phone == nil {
		s.phone = &sum
		return nil
	}
	if *s.phone != sum {
		return errClass("bind phone", ErrPhoneChanged)
	}
	return nil
}

func (s *memoryStore) Maintain() error {
	if err := s.lock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	s.evict()
	return nil
}

// evict applies the conversation, per-conversation and size caps (§11.4).
func (s *memoryStore) evict() {
	plan := planEvictionWith(s.view(), s.limits)
	for _, id := range plan.conversations {
		delete(s.convs, id)
		delete(s.messages, id)
		delete(s.pins, id) // an override follows its conversation out
	}
	for convID, ids := range plan.messages {
		for _, id := range ids {
			delete(s.messages[convID], id)
		}
	}
}

func (s *memoryStore) view() []threadView {
	views := make([]threadView, 0, len(s.convs)+len(s.messages))
	seen := map[string]bool{}
	for id, c := range s.convs {
		views = append(views, s.threadView(id, c.LastActivity))
		seen[id] = true
	}
	for id := range s.messages {
		if !seen[id] { // messages of a conversation not in the list
			views = append(views, s.threadView(id, time.Time{}))
		}
	}
	return views
}

func (s *memoryStore) threadView(convID string, lastActivity time.Time) threadView {
	v := threadView{convID: convID, lastActivity: lastActivity}
	for _, m := range s.messages[convID] {
		v.messages = append(v.messages, messageView{id: m.ID, timestamp: m.Timestamp, size: len(m.Text) + len(m.SenderName) + len(m.ID)})
	}
	return v
}

func (s *memoryStore) Wipe() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convs, s.messages, s.outbox, s.phone, s.pins = nil, nil, nil, nil, nil
	s.closed = true
	return nil
}

func (s *memoryStore) Close() error { return s.Wipe() }

func sortConversations(convs []domain.Conversation) {
	slices.SortFunc(convs, func(a, b domain.Conversation) int {
		if c := b.LastActivity.Compare(a.LastActivity); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

func sortMessagesNewestFirst(msgs []domain.Message) {
	slices.SortFunc(msgs, func(a, b domain.Message) int {
		return compareMessages(b.Timestamp, b.ID, a.Timestamp, a.ID)
	})
}

// compareMessages orders messages by (timestamp, ID): the memory store's page
// order, so its cursor is exact on ties like the bbolt store's.
func compareMessages(at time.Time, aID string, bt time.Time, bID string) int {
	if c := at.Compare(bt); c != 0 {
		return c
	}
	return cmp.Compare(aID, bID)
}
