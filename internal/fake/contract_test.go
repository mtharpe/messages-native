package fake_test

import (
	"testing"

	"messages-native/internal/domain"
	"messages-native/internal/fake"
	"messages-native/internal/messengertest"
)

func newFake(*testing.T) domain.Messenger { return fake.New(fake.Options{}) }

func TestContract(t *testing.T) {
	messengertest.Run(t, newFake)
}

// The options a live gmclient run uses: an explicit target, and live mode
// (the send tests skip without SendTo).
func TestContractWithExplicitTarget(t *testing.T) {
	messengertest.Run(t, newFake, messengertest.Live(), messengertest.SendTo("conv-3"))
}

func TestContractLiveWithoutTarget(t *testing.T) {
	messengertest.Run(t, newFake, messengertest.Live())
}
