package avatar

import (
	"testing"

	"messages-native/internal/messengertest"
)

// The fixtures the Messenger contract feeds through the port are the ones
// this package must refuse (or accept): the two lists cannot drift apart.
func TestPortFixturesMeetTheDecoderRules(t *testing.T) {
	accepted := map[string]bool{
		messengertest.FixtureSmallJPEG: true,
		messengertest.FixtureMediumPNG: true,
		messengertest.FixturePNG16:     true,
		// The port drops nothing by content, so the unrequested entry is a
		// valid photo: only the request filter keeps it out.
		messengertest.FixtureUnrequested: true,
	}
	for name, raw := range messengertest.HostileThumbnails() {
		_, err := Process(raw)
		if accepted[name] && err != nil {
			t.Errorf("%s: refused (%v), want accepted", name, err)
		}
		if !accepted[name] && err == nil {
			t.Errorf("%s: accepted, want refused", name)
		}
	}
}
