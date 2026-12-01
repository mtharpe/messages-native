package gmclient

import "time"

const (
	// qrLifetime is how long a QR code is valid before it is refreshed
	// (the bridge uses 30 s).
	qrLifetime = 30 * time.Second
	// qrAttempts is how many QR codes are shown before pairing times out.
	qrAttempts = 6
	// pairSettleDelay is the minimum wait between pairing and Connect:
	// reconnecting sooner makes the phone drop the new pairing.
	pairSettleDelay = 2 * time.Second
	// eventBufferSize is the capacity of the Events channel.
	eventBufferSize = 256
	// queueHighWater is the libgm event backlog that gets logged (once per
	// crossing) as a sign the consumer is stuck; events are never dropped.
	queueHighWater = 10_000
	// statusMemory bounds how many message statuses are remembered to keep
	// status changes monotonic.
	statusMemory = 2048
	// watchdogRetryWindow: a second stall within this window after
	// SetActiveSession escalates to Reconnect.
	watchdogRetryWindow = 5 * time.Minute
	// requestTimeout bounds the watchdog's own requests.
	requestTimeout = 30 * time.Second
	// gaiaUpdateBuffer holds the emoji and the result, so the run never
	// blocks on a reader.
	gaiaUpdateBuffer = 2
	// maxEmojiRunes bounds the emoji libgm hands us (R-GA-9): the longest in
	// its lists is a ZWJ sequence of a few code points.
	maxEmojiRunes = 8
	// remoteUnpairTimeout bounds the phone/Google unpair request at logout
	// (R-GA-8: best effort, then the local wipe always happens).
	remoteUnpairTimeout = 5 * time.Second
	// deviceName is how this computer is listed on the phone.
	deviceName = "Messages Native"
	// mediaPlaceholder stands for media, which v1 does not show.
	mediaPlaceholder = "[Attachment]"
)
