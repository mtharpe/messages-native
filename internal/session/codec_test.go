package session

import (
	"bytes"
	"compress/zlib"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// realSizeAuthData builds a JSON blob shaped like libgm's AuthData
// (v0.2611.0) with worst-case field sizes: a 1 KB Tachyon token, a P-256 JWK,
// AES/HMAC keys, two devices and three UUIDs. Random bytes do not compress,
// so this is an upper bound for the real thing (ADR §3.9, R-KC-7).
func realSizeAuthData(t *testing.T) []byte {
	t.Helper()
	rb := func(n int) []byte {
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw := base64.RawURLEncoding.EncodeToString
	device := map[string]any{"user_id": 123456789012345, "source_id": raw(rb(24)), "network": "Bugle"}
	blob, err := json.Marshal(map[string]any{
		"request_crypto":     map[string]any{"aes_key": rb(32), "hmac_key": rb(32)},
		"refresh_key":        map[string]any{"kty": "EC", "crv": "P-256", "d": raw(rb(32)), "x": raw(rb(32)), "y": raw(rb(32))},
		"browser":            device,
		"mobile":             device,
		"tachyon_token":      rb(1024),
		"tachyon_expiry":     "2026-11-28T18:00:00.123456789Z",
		"tachyon_ttl":        86400000000,
		"web_encryption_key": rb(32),
		"session_id":         "0f8fad5b-d9cb-469f-a165-70867728950e",
		"dest_reg_id":        "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		"dest_phone_id":      1234567890123,
		"pairing_id":         "16fd2706-8baf-433b-82eb-8c7fada847da",
	})
	if err != nil {
		t.Fatal(err)
	}
	return blob
}

func TestCodecRoundTripsRealSizeAuthData(t *testing.T) {
	blob := realSizeAuthData(t)
	encoded, err := encodeBlob(blob)
	if err != nil {
		t.Fatalf("encode a real-size AuthData (%d bytes): %v", len(blob), err)
	}
	if len(encoded) > maxStoredLen {
		t.Fatalf("encoded length %d over cap %d", len(encoded), maxStoredLen)
	}
	got, err := decodeBlob(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !bytes.Equal(got, blob) {
		t.Fatal("round trip changed the blob")
	}
	t.Logf("AuthData %d bytes -> stored %d chars (cap %d)", len(blob), len(encoded), maxStoredLen)
}

func TestEncodeRejectsEmptyAndOversizedBlobs(t *testing.T) {
	if _, err := encodeBlob(nil); !errors.Is(err, ErrEmptyBlob) {
		t.Fatalf("empty: got %v, want ErrEmptyBlob", err)
	}
	incompressible := make([]byte, maxStoredLen) // its base64 alone is over the cap
	if _, err := rand.Read(incompressible); err != nil {
		t.Fatal(err)
	}
	if _, err := encodeBlob(incompressible); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%d B random: got %v, want ErrTooLarge", maxStoredLen, err)
	}
	if _, err := encodeBlob(make([]byte, maxBlobLen+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over maxBlobLen: got %v, want ErrTooLarge", err)
	}
}

func zlibBase64(t *testing.T, data []byte) string {
	t.Helper()
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestDecodeRejectsCorruptValues(t *testing.T) {
	cases := map[string]string{
		"empty":            "",
		"no prefix":        zlibBase64(t, []byte("CANARY-TOKEN-1")),
		"wrong prefix":     "v2:" + zlibBase64(t, []byte("CANARY-TOKEN-1")),
		"bad base64":       blobPrefix + "CANARY-TOKEN-1!!",
		"not zlib":         blobPrefix + base64.StdEncoding.EncodeToString([]byte("CANARY-TOKEN-1")),
		"empty plaintext":  blobPrefix + zlibBase64(t, nil),
		"decompress bomb":  blobPrefix + zlibBase64(t, make([]byte, maxBlobLen+1)),
		"truncated stream": blobPrefix + zlibBase64(t, []byte("CANARY-TOKEN-1 and more"))[:12],
	}
	for name, stored := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := decodeBlob(stored)
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("got %v, want ErrCorrupt", err)
			}
			if got != nil {
				t.Fatal("corrupt value returned data")
			}
			if strings.Contains(err.Error(), "CANARY") {
				t.Fatalf("error quotes stored data: %q", err)
			}
		})
	}
}
