package preview

import (
	"context"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// Logout implements view.Backend: the fake unpairs, and the Unpaired state
// clears everything (onState). A forced Unpair failure (FailNextUnpair)
// still wipes, and raises BannerUnpairFailed, as the Controller must. Both
// raise BannerLoggedOut: the pasted cookies are not revoked (R-GA-8).
func (b *Backend) Logout() {
	b.mu.Lock()
	failUnpair := b.failNextUnpair
	b.failNextUnpair = false
	b.status.PreservedCache = false
	b.mu.Unlock()
	b.goRun(func(ctx context.Context) {
		b.addBanner(view.BannerLoggedOut)
		if failUnpair {
			b.addBanner(view.BannerUnpairFailed)
			b.fake.SetState(domain.StateUnpaired, nil) // local wipe anyway
			return
		}
		if err := b.fake.Unpair(ctx); err != nil {
			b.onState(domain.StateUnpaired, domain.CauseNone)
		}
	})
}

// PendingOutbox implements view.Backend.
func (b *Backend) PendingOutbox() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, all := range b.history {
		for _, m := range all {
			if m.FromMe && (m.Status == domain.StatusQueued || m.Status == domain.StatusFailed ||
				m.Status == domain.StatusUnconfirmed) {
				n++
			}
		}
	}
	return n
}

// Reconnect implements view.Backend.
func (b *Backend) Reconnect() { b.goConnect() }

func (b *Backend) addBanner(banner view.Banner) {
	b.mu.Lock()
	if !b.status.HasBanner(banner) {
		b.status.Banners = append(b.status.Banners, banner)
	}
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.StatusChanged})
}

// removeBannerLocked drops a banner. Call with mu held.
func (b *Backend) removeBannerLocked(banner view.Banner) {
	kept := b.status.Banners[:0]
	for _, x := range b.status.Banners {
		if x != banner {
			kept = append(kept, x)
		}
	}
	b.status.Banners = kept
}

// ClearCache implements view.Backend: the stand-in cache is emptied, the
// session kept, and a Ready backend re-syncs.
func (b *Backend) ClearCache() {
	b.mu.Lock()
	b.convs, b.history, b.windows = nil, map[string][]domain.Message{}, map[string]*window{}
	b.avatars = map[string]*avatarState{} // photos go with the cache (ADR §13.4)
	b.status.PreservedCache = false
	ready := b.status.State == domain.StateReady
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.StatusChanged}, view.Change{Kind: view.ConversationsChanged})
	if ready {
		b.goRun(b.syncAfterReady)
	}
}
