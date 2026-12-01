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
	// PairingEmoji: Google-account pairing; Emoji is the picture to tap on the
	// phone. It replaces the previous one.
	PairingEmoji
)

// PairingUpdate is one step of StartPairing or StartGaiaPairing. QR is set
// only for PairingQR and is key material: render it, never log or store it.
// Emoji is set only for PairingEmoji: not key material, but never logged
// (R-GA-9); draw it locally, never fetch an image for it.
type PairingUpdate struct {
	Step  PairingStep
	QR    Secret
	Emoji string
	Err   error
}
