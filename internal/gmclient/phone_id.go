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

// sessionPhone is the part of libgm's AuthData JSON that names the phone.
// AuthData.Mobile is set once, at pairing (libgm pair.go), and token refreshes
// never touch it; PairingID is only set for Google-account pairing.
type sessionPhone struct {
	Mobile struct {
		SourceID string `json:"sourceID"`
	} `json:"mobile"`
}

// PairedPhoneID returns a hash of the paired phone's device ID
// (AuthData.Mobile.SourceID). The raw value can be an e-mail address with
// Google-account pairing, so it never leaves this package.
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
	if err := json.Unmarshal(session, &phone); err != nil || phone.Mobile.SourceID == "" {
		return "", domain.ErrSessionCorrupt // never wrap: the JSON error can quote the blob
	}
	sum := sha256.Sum256([]byte(phoneIDLabel + phone.Mobile.SourceID))
	return hex.EncodeToString(sum[:])[:phoneIDHexLength], nil
}
