package config

import "testing"

// Release builds never pass the -X flag: list photos stay off by default.
// With the benchmark's flag (go test -ldflags '-X …avatarsInListFlag=true')
// the switch must follow it.
func TestAvatarsInListFollowsOnlyTheBuildFlag(t *testing.T) {
	switch avatarsInListFlag {
	case "":
		if AvatarsInList {
			t.Fatal("AvatarsInList is on without the build flag")
		}
	case "true":
		if !AvatarsInList {
			t.Fatal("AvatarsInList is off with the build flag set to true")
		}
	default:
		if AvatarsInList {
			t.Fatalf("AvatarsInList is on for flag %q; only \"true\" turns it on", avatarsInListFlag)
		}
	}
}
