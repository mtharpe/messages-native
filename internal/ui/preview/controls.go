package preview

import (
	"messages-native/internal/domain"
	"messages-native/internal/ui/port"
)

// SetState forces a connection state (preview menu, tests).
func (b *Backend) SetState(state domain.ConnState) { b.fake.SetState(state, nil) }

// SetOffline toggles the "network unreachable" flag.
func (b *Backend) SetOffline(offline bool) {
	b.mu.Lock()
	b.status.Offline = offline
	b.mu.Unlock()
	b.notify(port.Change{Kind: port.StatusChanged})
}

// SetBanners replaces the active banners.
func (b *Backend) SetBanners(banners ...port.Banner) {
	b.mu.Lock()
	b.status.Banners = append([]port.Banner(nil), banners...)
	b.mu.Unlock()
	b.notify(port.Change{Kind: port.StatusChanged})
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
