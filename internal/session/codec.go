package session

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"io"
	"strings"
)

// Stored values are "<prefix>" + base64(zlib(blob)) (docs/architecture.md
// §3.9, R-KC-7). The version prefix lets a later format be told apart.
const blobPrefix = "v1:"

// maxStoredLen caps the encoded value. go-keyring's macOS backend rejects a
// `security` command over 4096 bytes; it base64-encodes our value again and
// adds about 90 bytes of command, so about 3000 characters fit. The cap is
// enforced on every OS so a size problem shows up in Linux CI, not on a Mac.
const maxStoredLen = 2900

// maxBlobLen caps the decompressed size, so a tampered keychain value cannot
// expand into a memory bomb. A real AuthData is about 1-3 KB.
const maxBlobLen = 64 << 10

// encodeBlob compresses and encodes the blob for the keychain.
func encodeBlob(blob []byte) (string, error) {
	if len(blob) == 0 {
		return "", ErrEmptyBlob
	}
	if len(blob) > maxBlobLen {
		return "", ErrTooLarge
	}
	var compressed bytes.Buffer
	w, err := zlib.NewWriterLevel(&compressed, zlib.BestCompression)
	if err != nil {
		return "", err
	}
	_, writeErr := w.Write(blob)
	closeErr := w.Close()
	defer clear(compressed.Bytes()) // best effort, R-PR-2
	if writeErr != nil || closeErr != nil {
		// Cannot happen on a bytes.Buffer. Report it as transient so the
		// caller never deletes anything because of it; kind stays a sentinel.
		return "", ErrUnavailable
	}
	encoded := blobPrefix + base64.StdEncoding.EncodeToString(compressed.Bytes())
	if len(encoded) > maxStoredLen {
		return "", ErrTooLarge
	}
	return encoded, nil
}

// decodeBlob reverses encodeBlob. Every failure is ErrCorrupt with no detail,
// so no error string can quote the stored bytes (R-KC-6).
func decodeBlob(stored string) ([]byte, error) {
	payload, ok := strings.CutPrefix(stored, blobPrefix)
	if !ok {
		return nil, ErrCorrupt
	}
	compressed, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, ErrCorrupt
	}
	defer clear(compressed)
	r, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, ErrCorrupt
	}
	defer r.Close()
	blob, err := io.ReadAll(io.LimitReader(r, maxBlobLen+1))
	if err != nil || len(blob) == 0 || len(blob) > maxBlobLen {
		clear(blob)
		return nil, ErrCorrupt
	}
	return blob, nil
}
