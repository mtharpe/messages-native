package gmclient

import (
	"sync"

	"messages-native/internal/domain"
)

// statusRank orders statuses; Failed is final and ranks with Delivered.
var statusRank = map[domain.MessageStatus]int{
	domain.StatusSending:   0,
	domain.StatusSent:      1,
	domain.StatusDelivered: 2,
	domain.StatusFailed:    2,
}

// statusTracker drops status changes that would go backwards (the phone can
// replay an older status), so the app sees a monotonic progression. One
// exception: Sending after Failed starts a retry under the same tmp ID (the
// outbox keeps the tmp ID for crash dedup), so the key starts over.
type statusTracker struct {
	mu   sync.Mutex
	last map[string]domain.MessageStatus
}

func newStatusTracker() *statusTracker {
	return &statusTracker{last: map[string]domain.MessageStatus{}}
}

// forget drops what is known about key, so a later resend under the same
// tmp ID (StatusUnconfirmed in the app) reports Sending again.
func (s *statusTracker) forget(key string) {
	s.mu.Lock()
	delete(s.last, key)
	s.mu.Unlock()
}

// advance records status for key and reports whether it is new and forward.
func (s *statusTracker) advance(key string, status domain.MessageStatus) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, seen := s.last[key]
	retry := previous == domain.StatusFailed && status == domain.StatusSending
	if seen && !retry && (previous == status || statusRank[status] < statusRank[previous] || previous.IsFinal()) {
		return false
	}
	if len(s.last) >= statusMemory {
		s.last = map[string]domain.MessageStatus{} // bounded memory; a rare repeat is harmless
	}
	s.last[key] = status
	return true
}
