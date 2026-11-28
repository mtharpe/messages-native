package gmclient

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"sync"

	"github.com/rs/zerolog"
)

// libgmLogFields are the only fields of a libgm log line that reach the
// debug output. libgm logs decrypted payloads, raw long-poll blocks, HTTP
// response bodies and message IDs at Warn and Error level, so a level cap
// alone is not enough (R-LG-1 audit, docs/protocol-findings.md §7).
var libgmLogFields = map[string]bool{
	zerolog.LevelFieldName:     true,
	zerolog.TimestampFieldName: true,
	zerolog.MessageFieldName:   true,
}

// newLibgmLogger returns the logger handed to libgm: Nop unless debug is on,
// otherwise capped at Info and reduced to libgmLogFields.
func newLibgmLogger(debug bool, out io.Writer) zerolog.Logger {
	if !debug || out == nil {
		return zerolog.Nop()
	}
	return zerolog.New(&allowlistWriter{out: out}).Level(zerolog.InfoLevel).
		With().Timestamp().Str("component", "libgm").Logger()
}

// allowlistWriter rewrites each JSON log line, keeping allowlisted fields
// plus "component". A line that is not valid JSON is dropped.
type allowlistWriter struct {
	mu  sync.Mutex
	out io.Writer
}

func (w *allowlistWriter) Write(line []byte) (int, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(line, &fields); err != nil {
		return len(line), nil
	}
	kept := make(map[string]json.RawMessage, len(libgmLogFields)+1)
	for key, value := range fields {
		if libgmLogFields[key] || key == "component" {
			kept[key] = value
		}
	}
	encoded, err := json.Marshal(kept)
	if err != nil {
		return len(line), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.out.Write(append(encoded, '\n')); err != nil {
		return 0, err
	}
	return len(line), nil
}

// redactedIDLength is how many hex characters of an ID's hash are logged.
const redactedIDLength = 4

// redact turns an identifier (conversation, message, participant) into a
// short hash suffix, so logs can correlate events without exposing the ID,
// which may contain a phone number (R-LG-2).
func redact(id string) string {
	if id == "" {
		return "-"
	}
	sum := sha256.Sum256([]byte(id))
	encoded := hex.EncodeToString(sum[:])
	return "…" + encoded[len(encoded)-redactedIDLength:]
}
