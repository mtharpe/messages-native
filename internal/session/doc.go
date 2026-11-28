// Package session keeps the app's secrets in the OS keychain: the libgm
// session blob (SecretStore) and the master key of the message cache
// (CacheKeyStore). There is no file fallback: when the keyring is unavailable
// the stores return ErrUnavailable and the caller runs without persistence
// (docs/security.md R-KC-1, R-KC-2, R-AR-2).
package session
