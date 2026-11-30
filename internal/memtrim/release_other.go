//go:build !linux || !cgo

package memtrim

// releaseC has nothing to do without glibc: macOS's allocator returns free
// pages by itself, and a cgo-less build has no C heap of ours.
func releaseC() {}
