// Package memtrim holds the process memory policy (docs/architecture.md
// §11.7): the Go runtime limits set at startup, and Release, which hands
// freed memory back to the OS when the app goes idle. Measured in #25: at
// idle the Go heap stayed resident at its growth target (about twice the live
// heap, since an idle app never triggers a GC), and glibc kept freed C
// allocations (GL driver, Fyne) on its main heap.
package memtrim
