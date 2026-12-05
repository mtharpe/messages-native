package session

// maxStoredLen on macOS: go-keyring's darwin backend rejects a `security`
// command over 4096 bytes; it base64-encodes our value again and adds about
// 90 bytes of command, so about 3000 characters fit. It stays until the
// signed macOS release moves darwin to the Security framework (ADR §3.8, F1)
// or turns on envelope encryption (R-KC-8); a large Gaia jar can exceed it
// (#41, accepted for source builds in v1).
const maxStoredLen = 2900
