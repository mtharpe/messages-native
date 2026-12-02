package preview

import (
	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// SetState forces a connection state (preview menu, tests).
func (b *Backend) SetState(state domain.ConnState) { b.fake.SetState(state, nil) }

// SetStateWithCause forces a connection state and its reason in the preview.
func (b *Backend) SetStateWithCause(state domain.ConnState, cause domain.ConnCause) {
	b.fake.SetStateWithCause(state, cause, nil)
}

// FailNextTakeOver makes the next UseHere end paused with CauseTakeOverFailed.
func (b *Backend) FailNextTakeOver() { b.fake.FailNextTakeOver() }

// SessionClaims exposes the fake's connect/claim counts for preview tests.
func (b *Backend) SessionClaims() (connects, claims int) { return b.fake.SessionClaims() }

// UnconfirmNextSend makes the next send end Unconfirmed (outcome unknown).
func (b *Backend) UnconfirmNextSend() {
	b.mu.Lock()
	b.unconfirmNextSend = true
	b.mu.Unlock()
	b.FailNextSend()
}

// FailNextUnpair makes the next Logout behave as if the phone was offline.
func (b *Backend) FailNextUnpair() {
	b.mu.Lock()
	b.failNextUnpair = true
	b.mu.Unlock()
}

// SignOutFatal simulates a fatal auth error: wipe and Unpaired, cause Auth.
func (b *Backend) SignOutFatal() {
	b.fake.SetStateWithCause(domain.StateUnpaired, domain.CauseAuth, nil)
}

// FailConnection puts the client in StateError (server cause).
func (b *Backend) FailConnection() {
	b.fake.SetStateWithCause(domain.StateError, domain.CauseServer, nil)
}

// GoOffline reports a network failure while reconnecting.
func (b *Backend) GoOffline() {
	b.fake.SetStateWithCause(domain.StateReconnecting, domain.CauseNetwork, nil)
}

// SetBanners replaces the active banners.
func (b *Backend) SetBanners(banners ...view.Banner) {
	b.mu.Lock()
	b.status.Banners = append([]view.Banner(nil), banners...)
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.StatusChanged})
}

// SetPreservedCache simulates an unreadable encrypted cache retained on disk.
func (b *Backend) SetPreservedCache(preserved bool) {
	b.mu.Lock()
	b.status.PreservedCache = preserved
	b.mu.Unlock()
	b.notify(view.Change{Kind: view.StatusChanged})
}

// Receive makes the fake deliver an incoming message.
func (b *Backend) Receive(convID, text string) error {
	_, err := b.fake.Receive(convID, text)
	return err
}

// FailNextSend makes the next send fail.
func (b *Backend) FailNextSend() { b.fake.FailNextSend(errPreviewSendFailure) }

type previewError string

func (e previewError) Error() string { return string(e) }

const errPreviewSendFailure = previewError("preview: forced send failure")
