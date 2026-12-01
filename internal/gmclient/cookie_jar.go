package gmclient

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// Cookie-jar persistence (R-GA-6, ADR §14.4). libgm rotates the Google
// cookies from Google's responses, often with no AuthTokenRefreshed (spike
// #26), and the jar gains cookies that were never pasted. So while connected
// the jar's digest is compared every config.CookieCheckInterval, after a token
// refresh and at Close; on a change the whole session (AuthData with the whole
// jar, never a partial one) is re-made and SessionChanged tells the app to
// save it. The digest stays in memory; it is never logged.

// sessionCookiesKey is the JSON field of libgm's AuthData that holds the jar.
const sessionCookiesKey = "cookies"

// jarDigest hashes the jar in name order. An empty jar (a QR session) has the
// zero digest.
func jarDigest(jar map[string]string) [sha256.Size]byte {
	if len(jar) == 0 {
		return [sha256.Size]byte{}
	}
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(jar)) {
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write([]byte(jar[name]))
		h.Write([]byte{0})
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

// sessionJar reads the jar of a marshalled session (empty if it has none).
func sessionJar(session []byte) map[string]string {
	var fields struct {
		Cookies map[string]string `json:"cookies"`
	}
	if json.Unmarshal(session, &fields) != nil {
		return nil
	}
	return fields.Cookies
}

// withJar returns the session with its jar replaced by jar. Every other field
// of the last full snapshot (pairing or token refresh) is kept byte for byte:
// only the cookies change between snapshots, and they are read under libgm's
// cookie lock, so this never races libgm's other writes to AuthData. This
// rests on libgm internals (v0.2611.0: after pairing, only the token refresh,
// which fires AuthTokenRefreshed, and the jar write AuthData): re-check on
// every libgm upgrade (R-SC-1).
func withJar(session []byte, jar map[string]string) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(session, &fields); err != nil {
		return nil, domain.ErrSessionCorrupt // never wrap: it can quote the blob
	}
	encoded, err := json.Marshal(jar)
	if err != nil {
		return nil, fmt.Errorf("%w: cookie jar encoding", domain.ErrProtocol)
	}
	fields[sessionCookiesKey] = encoded
	out, err := json.Marshal(fields)
	clear(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: session encoding", domain.ErrProtocol)
	}
	return out, nil
}

// watchCookieJar runs for one connection, until stop ends (dropConnection).
func (c *Client) watchCookieJar(stop context.Context, proto protocol, generation uint64) {
	defer c.workers.Done()
	interval := c.timing.cookieCheck
	if interval <= 0 {
		interval = config.CookieCheckInterval
	}
	for {
		select {
		case <-stop.Done():
			return
		case <-c.done:
			return
		case <-c.timing.after(interval):
			if c.saveRotatedJar(proto, generation) {
				c.emit(domain.SessionChanged{})
			}
		}
	}
}

// saveRotatedJar re-makes the session when the live jar differs from the
// saved one. It reports whether the session changed.
//
// The jar is read under c.mu (lock order c.mu, then libgm's CookiesLock, as
// for MarshalSession in the handler), so a refresh snapshot applied meanwhile
// can never be overwritten by an older jar.
func (c *Client) saveRotatedJar(proto protocol, generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation || c.session == nil {
		return false
	}
	jar := proto.CookieJar()
	defer clear(jar)
	digest := jarDigest(jar)
	if digest == c.savedJarDigest() {
		return false
	}
	updated, err := withJar(c.session, jar)
	if err != nil {
		c.log.Error().Str("class", string(classify(err))).Msg("rotated cookies not saved")
		return false
	}
	c.setSession(updated)
	c.jarSum = &digest
	c.log.Info().Int("cookies", len(jar)).Msg("cookie jar rotated, session re-saved")
	return true
}

// setSession replaces the session and forgets the saved jar digest. Call with
// mu held.
func (c *Client) setSession(data []byte) {
	c.session, c.jarSum = data, nil
}

// savedJarDigest is the digest of the saved session's jar, computed once per
// session and kept in memory, so the minute check does not re-parse the blob
// (T8). Call with mu held.
func (c *Client) savedJarDigest() [sha256.Size]byte {
	if c.jarSum == nil {
		sum := jarDigest(sessionJar(c.session))
		c.jarSum = &sum
	}
	return *c.jarSum
}
