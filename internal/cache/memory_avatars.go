package cache

import "time"

// Memory mode keeps no photos (docs/architecture.md §13.4): the Controller's
// LRU holds the few decoded ones for this session, and nothing else exists.

func (s *memoryStore) Avatar(participantID string) (Avatar, bool, error) {
	if err := checkID("participant ID", participantID); err != nil {
		return Avatar{}, false, err
	}
	if err := s.lock(); err != nil {
		return Avatar{}, false, err
	}
	s.mu.Unlock()
	return Avatar{}, false, nil
}

func (s *memoryStore) PutAvatar(participantID string, _ []byte, _ time.Time) error {
	if err := checkAvatarID(participantID); err != nil {
		return err
	}
	if err := s.lock(); err != nil {
		return err
	}
	s.mu.Unlock()
	return nil
}
