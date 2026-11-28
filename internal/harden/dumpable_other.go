//go:build !linux

package harden

// disableDumpable has no equivalent outside Linux; RLIMIT_CORE still applies.
func disableDumpable() error { return nil }
