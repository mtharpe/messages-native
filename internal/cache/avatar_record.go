package cache

import (
	"encoding/binary"
	"time"

	"messages-native/internal/config"
)

// Avatar is one cached contact photo (docs/architecture.md §13.4): our own
// re-encoded thumbnail, never the phone's bytes. An empty JPEG is "no photo",
// cached too so the phone is not asked again before AvatarRefreshAfter.
type Avatar struct {
	ParticipantID string
	JPEG          []byte
	FetchedAt     time.Time
}

// The avatar plaintext is binary, not JSON (base64 would not fit the record):
//
//	idLen uint16 ‖ id ‖ fetchedAt int64 (Unix ns) ‖ jpegLen uint32 ‖ jpeg ‖ zeros
//
// always exactly config.AvatarRecordSize bytes, so every sealed avatar record
// has one size whatever it holds (R-CA-10).
const (
	avatarIDLenBytes   = 2
	avatarTimeBytes    = 8
	avatarJPEGLenBytes = 4
	avatarHeaderBytes  = avatarIDLenBytes + avatarTimeBytes + avatarJPEGLenBytes
	// avatarMaxIDBytes is the longest participant ID a record can hold with
	// an empty photo (and that uint16 can count).
	avatarMaxIDBytes = min(config.AvatarRecordSize-avatarHeaderBytes, 1<<16-1)
)

// encodeAvatar returns the fixed-size plaintext. A photo that does not fit
// next to its ID is stored as "no photo", never truncated (R-CA-10, MUST);
// stored reports which. An ID too long for any record is invalid.
func encodeAvatar(a Avatar) (plain []byte, stored bool, err error) {
	if err := checkAvatarID(a.ParticipantID); err != nil {
		return nil, false, err
	}
	jpeg := a.JPEG
	if len(jpeg) > config.AvatarMaxStoredBytes || avatarHeaderBytes+len(a.ParticipantID)+len(jpeg) > config.AvatarRecordSize {
		jpeg = nil
	}
	plain = make([]byte, config.AvatarRecordSize)
	at := 0
	binary.BigEndian.PutUint16(plain[at:], uint16(len(a.ParticipantID)))
	at += avatarIDLenBytes
	at += copy(plain[at:], a.ParticipantID)
	binary.BigEndian.PutUint64(plain[at:], uint64(unixNano(a.FetchedAt)))
	at += avatarTimeBytes
	binary.BigEndian.PutUint32(plain[at:], uint32(len(jpeg)))
	at += avatarJPEGLenBytes
	copy(plain[at:], jpeg)
	return plain, len(jpeg) == len(a.JPEG), nil
}

func checkAvatarID(id string) error {
	if err := checkID("participant ID", id); err != nil {
		return err
	}
	if len(id) > avatarMaxIDBytes {
		return invalid("participant ID too long")
	}
	return nil
}

// decodeAvatar parses a plaintext made by encodeAvatar; any inconsistency
// (which the seal already makes unlikely) is a damaged record.
func decodeAvatar(plain []byte) (Avatar, bool) {
	if len(plain) != config.AvatarRecordSize {
		return Avatar{}, false
	}
	at := 0
	idLen := int(binary.BigEndian.Uint16(plain[at:]))
	at += avatarIDLenBytes
	if idLen == 0 || idLen > avatarMaxIDBytes || at+idLen+avatarTimeBytes+avatarJPEGLenBytes > len(plain) {
		return Avatar{}, false
	}
	id := string(plain[at : at+idLen])
	at += idLen
	fetched := fromUnixNano(int64(binary.BigEndian.Uint64(plain[at:])))
	at += avatarTimeBytes
	jpegLen := int(binary.BigEndian.Uint32(plain[at:]))
	at += avatarJPEGLenBytes
	if jpegLen > config.AvatarMaxStoredBytes || at+jpegLen > len(plain) {
		return Avatar{}, false
	}
	var jpeg []byte
	if jpegLen > 0 {
		jpeg = append([]byte(nil), plain[at:at+jpegLen]...)
	}
	return Avatar{ParticipantID: id, JPEG: jpeg, FetchedAt: fetched}, true
}
