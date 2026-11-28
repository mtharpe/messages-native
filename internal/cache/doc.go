// Package cache is the encrypted on-disk message cache (docs/architecture.md
// §11): one AES-256-GCM sealed record per item in a bbolt file, keyed by
// HMACs so no ID appears in clear. It gets its master key as bytes and never
// calls the keychain; it never logs content. NewMemory is the in-memory Store
// used when there is no keychain (nothing reaches the disk) and in tests.
package cache
