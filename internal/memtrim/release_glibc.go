//go:build linux && cgo

// malloc_trim is a glibc extension. The Linux targets are glibc distros and
// the Flatpak freedesktop runtime; a musl build (Alpine) with cgo would fail
// to link here and needs this file excluded.

package memtrim

/*
#include <malloc.h>
*/
import "C"

// releaseC returns glibc's free heap pages to the OS (they stay mapped but
// are no longer resident). Fyne's GL driver allocates through malloc, and
// glibc does not shrink a fragmented heap on its own.
func releaseC() { C.malloc_trim(0) }
