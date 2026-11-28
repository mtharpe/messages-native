package domain

// PairingStep says what a PairingUpdate carries.
type PairingStep int

const (
	// PairingQR: a new QR code to display; it replaces the previous one.
	PairingQR PairingStep = iota
	// PairingSucceeded: the phone scanned the code. The channel closes next.
	PairingSucceeded
	// PairingFailed: pairing stopped (timeout, error, cancel). Err says why.
	// The channel closes next.
	PairingFailed
)

// PairingUpdate is one step of StartPairing. QR is set only for PairingQR
// and is key material: render it, never log or store it.
type PairingUpdate struct {
	Step PairingStep
	QR   Secret
	Err  error
}
