package gmclient

import (
	"testing"

	"messages-native/internal/domain"
	"messages-native/internal/messengertest"
)

// TestContract runs the shared Messenger contract offline, against the
// synthetic phone.
func TestContract(t *testing.T) {
	messengertest.Run(t, func(*testing.T) domain.Messenger {
		return newTestClient(newPhone(), Options{})
	})
}
