package harden

import (
	"syscall"
	"testing"
)

// prGetDumpable is PR_GET_DUMPABLE from <linux/prctl.h>.
const prGetDumpable = 3

func TestApplyClearsDumpable(t *testing.T) {
	if err := Apply(); err != nil {
		t.Fatal(err)
	}
	dumpable, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prGetDumpable, 0, 0)
	if errno != 0 || dumpable != 0 {
		t.Fatalf("dumpable = %d (errno %v), want 0", dumpable, errno)
	}
}
