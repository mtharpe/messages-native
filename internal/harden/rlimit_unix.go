//go:build unix

package harden

import "syscall"

// disableCoreDumps sets RLIMIT_CORE to 0, so a crash never writes a core file
// holding keys or messages.
func disableCoreDumps() error {
	return syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 0, Max: 0})
}
