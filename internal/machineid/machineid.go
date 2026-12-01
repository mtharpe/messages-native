package machineid

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"

	"messages-native/internal/config"
)

// maxIDBytes caps what is read as a machine ID (a real one is 32 to 36 bytes).
const maxIDBytes = 256

// Binding returns this machine's binding, or ok=false when the OS machine ID
// cannot be read (some sandboxes): R-MM-2 then accepts today's unbound
// behaviour, without a banner.
func Binding() (binding []byte, ok bool) {
	raw, ok := readMachineID()
	defer clear(raw)
	if !ok {
		return nil, false
	}
	return bind(raw)
}

// bind hashes a raw machine ID. An empty or oversized ID is no ID.
func bind(raw []byte) ([]byte, bool) {
	id := bytes.TrimSpace(raw)
	if len(id) == 0 || len(id) > maxIDBytes {
		return nil, false
	}
	mac := hmac.New(sha256.New, []byte(config.MachineBindingLabel))
	mac.Write(id)
	return mac.Sum(nil), true
}
