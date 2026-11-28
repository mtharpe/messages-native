package preview

import (
	"context"

	"messages-native/internal/domain"
)

// StartPairing implements port.Backend. It forwards the fake's updates and,
// on success, connects. The QR passes through and is never kept here.
func (b *Backend) StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error) {
	updates, err := b.fake.StartPairing(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan domain.PairingUpdate)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer close(out)
		for u := range updates {
			if u.Step == domain.PairingSucceeded {
				b.goConnect()
			}
			select {
			case out <- u:
			case <-ctx.Done():
			case <-b.done:
			}
		}
	}()
	return out, nil
}
