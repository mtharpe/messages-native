package app

import (
	"time"

	"messages-native/internal/cache"
	"messages-native/internal/domain"
	"messages-native/internal/memtrim"
	"messages-native/internal/session"
)

// Deps are the Controller's collaborators. Production wiring is in
// cmd/messages-native; tests pass fakes.
type Deps struct {
	// NewMessenger builds the Messenger with the session restored from the
	// keychain (nil: unpaired). It is called once, in Start.
	NewMessenger func(session domain.SessionData) domain.Messenger
	// Sessions keeps the session blob; CacheKeys keeps the cache master key.
	Sessions  session.SecretStore
	CacheKeys session.CacheKeyStore
	// CacheDir is where the encrypted cache lives. Empty: cache.DefaultDir().
	CacheDir string
	// OpenCache opens the on-disk cache. Default: cache.Open.
	OpenCache func(dir string, key []byte) (cache.Store, error)
	// Now is the clock (message and outbox timestamps). Default: time.Now.
	Now func() time.Time
	// ReleaseMemory hands freed memory back to the OS when the app is idle.
	// Default: memtrim.Release.
	ReleaseMemory func()
}

func (d Deps) withDefaults() Deps {
	if d.OpenCache == nil {
		d.OpenCache = cache.Open
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.ReleaseMemory == nil {
		d.ReleaseMemory = memtrim.Release
	}
	return d
}
