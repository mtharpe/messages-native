package machineid

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

// ioregPath is the absolute path of ioreg, so no PATH lookup can swap it.
const ioregPath = "/usr/sbin/ioreg"

// ioregTimeout bounds the one ioreg call at launch.
const ioregTimeout = 5 * time.Second

// uuidKey is the IOPlatformExpertDevice property holding the hardware UUID.
var uuidKey = []byte(`"IOPlatformUUID" = "`)

func readMachineID() ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), ioregTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, ioregPath, "-rd1", "-c", "IOPlatformExpertDevice").Output()
	defer clear(out)
	if err != nil {
		return nil, false
	}
	return platformUUID(out)
}

// platformUUID extracts the quoted value after uuidKey, as a copy.
func platformUUID(out []byte) ([]byte, bool) {
	_, rest, found := bytes.Cut(out, uuidKey)
	if !found {
		return nil, false
	}
	value, _, closed := bytes.Cut(rest, []byte(`"`))
	if !closed || len(value) == 0 || len(value) > maxIDBytes {
		return nil, false
	}
	return bytes.Clone(value), true
}
