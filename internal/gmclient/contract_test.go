package gmclient

import (
	"sync"
	"testing"

	"messages-native/internal/domain"
	"messages-native/internal/messengertest"
)

// TestContract runs the shared Messenger contract offline, against the
// synthetic phone.
func TestContract(t *testing.T) {
	var mu sync.Mutex
	phones := map[domain.Messenger]*phone{}
	messengertest.Run(t, func(*testing.T) domain.Messenger {
		ph := newPhone()
		c := newTestClient(ph, Options{})
		mu.Lock()
		phones[c] = ph
		mu.Unlock()
		return c
	}, messengertest.ThumbnailPhone(func(m domain.Messenger, answer map[string][]byte) {
		mu.Lock()
		ph := phones[m]
		mu.Unlock()
		ph.setThumbnails(answer)
	}))
}
