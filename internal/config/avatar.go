package config

import "time"

// Contact photos (docs/architecture.md §13, docs/security.md R-IN-5, R-CA-10).
// The photos come only from the phone over the paired relay; every limit here
// is applied to bytes we do not trust.
const (
	// AvatarBatchSize is the most participant IDs asked of the phone in one
	// request (gmclient refuses more). libgm holds the whole answer in memory
	// before it is filtered: do not raise without re-running the #16 benchmark.
	AvatarBatchSize = 25
	// AvatarMaxInputBytes is the largest photo accepted from the phone.
	AvatarMaxInputBytes = 512 << 10
	// AvatarMaxSide is the largest width or height decoded.
	AvatarMaxSide = 1024
	// AvatarMaxPixels is the largest width × height decoded (a 1,024² image).
	AvatarMaxPixels = AvatarMaxSide * AvatarMaxSide
	// AvatarSide is the side of the square thumbnail we keep (the 60 px pin at 2×).
	AvatarSide = 120
	// AvatarJPEGQuality is the quality of our re-encoded thumbnail.
	AvatarJPEGQuality = 85
	// AvatarMaxStoredBytes is the largest re-encoded thumbnail kept; a larger
	// one counts as "no photo".
	AvatarMaxStoredBytes = 16 << 10
	// AvatarRecordOverheadBytes is the room left in a record for the
	// participant ID and the fetch time next to the thumbnail.
	AvatarRecordOverheadBytes = 64
	// AvatarRecordSize is the one size every avatar record is padded to,
	// "no photo" included, so the file does not tell who has a photo.
	AvatarRecordSize = AvatarMaxStoredBytes + AvatarRecordOverheadBytes
	// AvatarMaxCached caps the cached avatar records (about 6.6 MB).
	AvatarMaxCached = 400
	// AvatarRefreshAfter is the age after which a record is asked again.
	AvatarRefreshAfter = 7 * 24 * time.Hour
	// AvatarCooldown is the pause after the phone did not answer a batch.
	AvatarCooldown = 10 * time.Minute
	// AvatarLRUSize is the number of decoded thumbnails kept in RAM
	// (6 pins plus about 15 visible rows, with headroom).
	AvatarLRUSize = 32
	// AvatarInUseFor protects a thumbnail read this recently from eviction:
	// it belongs to a cell bound in the current burst of binds, and evicting
	// it would make that cell miss, reload and re-bind forever when more
	// cells are bound than AvatarLRUSize (a tall window with list photos).
	// The LRU grows past its size for those, then shrinks back.
	AvatarInUseFor = time.Second
	// AvatarLRUHardCap bounds that growth (about 7 MB of thumbnails): past
	// it, the oldest goes even if in use.
	AvatarLRUHardCap = 4 * AvatarLRUSize
)

// avatarsInListFlag is set only at build time, by the benchmark builds:
//
//	-ldflags '-X messages-native/internal/config.avatarsInListFlag=true'
//
// Release builds never set it. There is no environment variable and no
// runtime setting.
var avatarsInListFlag string

// AvatarsInList shows photos in the conversation list as well as in the pins.
// It stays off unless the #16 benchmark shows ≤ 5 MB PSS for it; anything but
// the build flag "true" means off. Read it, never assign it.
var AvatarsInList = avatarsInListFlag == "true"
