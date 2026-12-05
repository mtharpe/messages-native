//go:build !darwin

package session

// maxStoredLen off macOS: the Secret Service carries the value over D-Bus,
// whose message limit is in MiB, so there is no small limit to fit. 16 KiB is
// about 5x the worst measured Gaia session (1 KB Tachyon token, 10-cookie
// rotated jar, about 3.1 K stored; #41) and still catches a runaway jar.
const maxStoredLen = 16384
