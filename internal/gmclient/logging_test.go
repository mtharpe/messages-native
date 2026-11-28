package gmclient

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"messages-native/internal/domain"
)

const canaryPrefix = "CANARY-"

func containsCanary(s string) bool { return strings.Contains(s, canaryPrefix) }

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLibgmLoggerIsNopByDefault(t *testing.T) {
	var out syncBuffer
	logger := newLibgmLogger(false, &out)
	logger.Error().Msg("anything")
	if out.String() != "" {
		t.Fatal("libgm logs written while debug is off")
	}
}

// The R-LG-1 audit: libgm logs decrypted payloads and response bodies at
// Warn/Error. Only level, time and message may pass, and nothing below Info.
func TestLibgmLoggerKeepsOnlyAllowlistedFields(t *testing.T) {
	var out syncBuffer
	logger := newLibgmLogger(true, &out)
	logger.Warn().
		Str("decrypted_data", "CANARY-BODY-payload").
		Bytes("resp_body", []byte("CANARY-TOKEN-body")).
		Strs("message_ids", []string{"CANARY-ID-1"}).
		Any("devices", map[string]string{"n": "CANARY-NUMBER"}).
		Msg("Got unknown event type")
	logger.Debug().Str("x", "CANARY-DEBUG").Msg("debug line")
	logged := out.String()
	if containsCanary(logged) {
		t.Fatalf("content leaked: %s", logged)
	}
	if !strings.Contains(logged, "Got unknown event type") || strings.Contains(logged, "debug line") {
		t.Fatalf("want the Warn message only: %s", logged)
	}
}

// R-LG-4: with every log at maximum, pairing, receiving, sending and errors
// leave no QR, token or body in the logs or in returned errors.
func TestCanaryNeverLogged(t *testing.T) {
	var out syncBuffer
	ourLog := zerolog.New(&out).Level(zerolog.TraceLevel)
	ph := newPhone()
	c := pairedClient(t, ph, Options{Log: &ourLog, LibgmDebug: true, LibgmLogOutput: &out})
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	awaitEvent(t, c, isState(domain.StateReady))

	if err := c.SendText(context.Background(), "conv-1", domain.NewTmpID(), canaryBody); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	ph.sendErr = errors.New("CANARY-BODY-in-error")
	sendErr := c.SendText(context.Background(), "conv-1", domain.NewTmpID(), canaryBody)
	ph.push(&events.ListenFatalError{Error: errors.New("CANARY-TOKEN-in-error")})
	ph.push(&gmproto.Settings{})
	awaitEvent(t, c, isState(domain.StateError))

	blob, _ := c.SessionBlob()
	for _, text := range []string{out.String(), sendErr.Error(), fmtAll(blob)} {
		if containsCanary(text) {
			t.Fatalf("canary leaked: %s", text)
		}
	}
}

func fmtAll(data domain.SessionData) string {
	var b strings.Builder
	for _, verb := range []string{"%v", "%s", "%x", "%#v"} {
		b.WriteString(sprintf(verb, data))
	}
	return b.String()
}

func TestRedact(t *testing.T) {
	got := redact("+15550100123")
	if strings.Contains(got, "555") || len([]rune(got)) != 1+redactedIDLength || redact("") != "-" {
		t.Fatalf("redact: %q", got)
	}
	if redact("a") == redact("b") {
		t.Fatal("different IDs must give different hashes")
	}
}
