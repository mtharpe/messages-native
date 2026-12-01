//go:build !linux && !darwin

package machineid

// readMachineID: no supported machine ID on this OS; the session stays unbound.
func readMachineID() ([]byte, bool) { return nil, false }
