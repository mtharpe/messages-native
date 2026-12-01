package session

import (
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// Machine binding of the keychain entries (docs/architecture.md §15.1,
// docs/security.md R-MM-2). The binding is machineid.Binding(), an HMAC of
// the OS machine ID: it identifies the machine without revealing its ID.
const (
	// accountTagBytes of the binding name this machine's keychain accounts,
	// so two machines' entries never collide in a synced store.
	accountTagBytes = 8
	// blobTagBytes of the binding are stored in the blob and checked at load.
	blobTagBytes = 16
	// boundBlobPrefix marks a bound blob: "v2:" + hex(tag) + ":" + the v1 payload.
	boundBlobPrefix = "v2:"
)

// boundAccount is this machine's account for an entry: "<base>-<hex>".
func boundAccount(base string, binding []byte) string {
	return base + "-" + hex.EncodeToString(binding[:min(accountTagBytes, len(binding))])
}

// bindingTag is the part of the binding a blob carries.
func bindingTag(binding []byte) []byte {
	return []byte(hex.EncodeToString(binding[:min(blobTagBytes, len(binding))]))
}

// bindEncoded turns an encoded v1 value into a bound v2 value. The cap of
// encodeBlob applies to the whole bound value.
func bindEncoded(encoded string, tag []byte) (string, error) {
	payload, ok := strings.CutPrefix(encoded, blobPrefix)
	if !ok {
		return "", ErrCorrupt
	}
	bound := boundBlobPrefix + string(tag) + ":" + payload
	if len(bound) > maxStoredLen {
		return "", ErrTooLarge
	}
	return bound, nil
}

// decodeBoundBlob checks the tag, then decodes the payload. Another tag is
// ErrForeign; a value that is not a bound blob is ErrCorrupt (we only ever
// write bound values to a bound account).
func decodeBoundBlob(stored string, tag []byte) ([]byte, error) {
	rest, ok := strings.CutPrefix(stored, boundBlobPrefix)
	if !ok {
		return nil, ErrCorrupt
	}
	got, payload, ok := strings.Cut(rest, ":")
	if !ok || len(got) != len(tag) {
		return nil, ErrCorrupt
	}
	if subtle.ConstantTimeCompare([]byte(got), tag) != 1 {
		return nil, ErrForeign
	}
	return decodeBlob(blobPrefix + payload)
}
