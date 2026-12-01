package machineid

import (
	"io"
	"os"
)

// idFiles are read in order: systemd's machine ID, then D-Bus's copy of it.
var idFiles = []string{"/etc/machine-id", "/var/lib/dbus/machine-id"}

func readMachineID() ([]byte, bool) {
	for _, path := range idFiles {
		if raw, ok := readCapped(path); ok {
			return raw, true
		}
	}
	return nil, false
}

// readCapped reads at most maxIDBytes+1 bytes, so an odd file cannot grow
// the read; bind refuses anything over maxIDBytes.
func readCapped(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxIDBytes+1))
	if err != nil || len(raw) == 0 {
		clear(raw)
		return nil, false
	}
	return raw, true
}
