package gmclient

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"messages-native/internal/domain"
)

// phoneIDLabel separates this hash from any other use of the same input.
const phoneIDLabel = "dev.messagesnative.app/phone-id/v1\x00"

// phoneIDHexLength is the length of the returned ID (128 bits).
const phoneIDHexLength = 32

// gaiaPhoneIDLabel separates Google-account sessions from QR ones.
const gaiaPhoneIDLabel = "dev.messagesnative.app/phone-id/gaia/v1\x00"

// noRegID is how libgm's JSON writes an unset uuid.UUID.
const noRegID = "00000000-0000-0000-0000-000000000000"

// sessionPhone is the part of libgm's AuthData JSON that names the phone.
// QR pairing: AuthData.Mobile is set once, at pairing (libgm pair.go), and
// token refreshes never touch it. Google-account pairing: Mobile is the
// account's web device, not the phone, and is rewritten by every Gaia sign-in;
// the phone is DestRegID, the registration the pairing targeted, set once by
// StartGaiaPairing.
type sessionPhone struct {
	Mobile struct {
		SourceID string `json:"sourceID"`
	} `json:"mobile"`
	DestRegID string `json:"dest_reg_id"`
}

// PairedPhoneID returns a hash of the paired phone's ID: AuthData.Mobile
// .SourceID for a QR session, AuthData.DestRegID for a Google-account one
// (see sessionPhone). The raw values never leave this package.
func (c *Client) PairedPhoneID() (string, error) {
	c.mu.Lock()
	session := c.session
	closed := c.closed
	c.mu.Unlock()
	switch {
	case closed:
		return "", domain.ErrClosed
	case session == nil:
		return "", domain.ErrNotPaired
	}
	return phoneIDFromSession(session)
}

func phoneIDFromSession(session []byte) (string, error) {
	var phone sessionPhone
	if err := json.Unmarshal(session, &phone); err != nil {
		return "", domain.ErrSessionCorrupt // never wrap: the JSON error can quote the blob
	}
	input := phoneIDLabel + phone.Mobile.SourceID
	if phone.DestRegID != "" && phone.DestRegID != noRegID {
		input = gaiaPhoneIDLabel + phone.DestRegID
	} else if phone.Mobile.SourceID == "" {
		return "", domain.ErrSessionCorrupt
	}
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])[:phoneIDHexLength], nil
}
