package harden

import "syscall"

// prSetDumpable is PR_SET_DUMPABLE from <linux/prctl.h>.
const prSetDumpable = 4

// disableDumpable clears the dumpable flag: no core dump, and other processes
// of the same user can no longer ptrace this one or read /proc/<pid>/mem.
func disableDumpable() error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0); errno != 0 {
		return errno
	}
	return nil
}
