package session

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"

	"messages-native/internal/config"
)

// R-KC-7 / R-GA-1 for a Google-account (Gaia) session (#41, #39 M1): the
// whole AuthData with its cookie jar, saved on the real path (encodeBlob,
// then bindEncoded for this machine's v2 account).
//
// Sources for the sizes:
//   - AuthData fields: libgm v0.2611.0 AuthData (pkg/libgm/client.go), the
//     same shape as realSizeAuthData.
//   - Pasted cookies: the allow-list, config.GaiaCookieNames (ADR §14.1).
//     Value lengths from the #26 spike's jar (as in gmclient's
//     TestGaiaSessionBlobSize): SID and OSID 151, HSID and SSID 17, APISID and
//     SAPISID 34, __Secure-1PSIDTS 87.
//   - Google-set cookies the jar gains within minutes (ADR §14.1):
//     SIDCC, __Secure-1PSIDCC, __Secure-3PSIDCC, 88 each.
//   - Tachyon token: no measured value exists. 300 B is the size assumed so
//     far, 1 KB the upper bound of realSizeAuthData, 4 KB a headroom case.
//
// Values are random (seeded, so the test is deterministic): random bytes do
// not compress, so each row is an upper bound for its sizes.
var (
	gaiaPastedCookieLengths = map[string]int{
		"SID": 151, "HSID": 17, "SSID": 17, "OSID": 151, "APISID": 34, "SAPISID": 34, "__Secure-1PSIDTS": 87,
	}
	gaiaGoogleSetCookieLengths = map[string]int{"SIDCC": 88, "__Secure-1PSIDCC": 88, "__Secure-3PSIDCC": 88}
)

const (
	gaiaSizeDraws = 20
	// gaiaMinMargin is the share of the cap a worst-case session must leave free.
	gaiaMinMargin = 0.10
	// darwinCommandLimit and darwinCommandText: go-keyring's `security -i`
	// line on macOS holds base64(stored) plus about 90 bytes of command.
	darwinCommandLimit = 4096
	darwinCommandText  = 90
	bindingBytes       = 32 // machineid.Binding is an HMAC-SHA256
	// darwinStoredCap is cap_darwin.go's maxStoredLen, logged on every OS so
	// a Linux run shows the macOS margin too.
	darwinStoredCap = 2900
)

type gaiaSizeRow struct {
	tokenBytes int
	rotatedJar bool // the 3 Google-set cookies on top of the 7 pasted ones
}

func (r gaiaSizeRow) String() string {
	jar := 7
	if r.rotatedJar {
		jar += len(gaiaGoogleSetCookieLengths)
	}
	return fmt.Sprintf("token %d B, %d cookies", r.tokenBytes, jar)
}

// gaiaAuthData builds one Gaia AuthData blob from a seeded source.
func gaiaAuthData(t *testing.T, row gaiaSizeRow, seed uint64) []byte {
	t.Helper()
	rng := rand.New(rand.NewChaCha8([32]byte{byte(seed), byte(seed >> 8), byte(row.tokenBytes), byte(row.tokenBytes >> 8)}))
	rb := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		return b
	}
	cookie := func(n int) string { return base64.RawURLEncoding.EncodeToString(rb(n))[:n] }
	raw := base64.RawURLEncoding.EncodeToString
	jar := map[string]string{}
	addCookies := func(lengths map[string]int) { // sorted, so each seed gives one session
		for _, name := range slices.Sorted(maps.Keys(lengths)) {
			jar[name] = cookie(lengths[name])
		}
	}
	addCookies(gaiaPastedCookieLengths)
	if row.rotatedJar {
		addCookies(gaiaGoogleSetCookieLengths)
	}
	device := map[string]any{"user_id": 123456789012345, "source_id": raw(rb(24)), "network": "Bugle"}
	blob, err := json.Marshal(map[string]any{
		"request_crypto":     map[string]any{"aes_key": rb(32), "hmac_key": rb(32)},
		"refresh_key":        map[string]any{"kty": "EC", "crv": "P-256", "d": raw(rb(32)), "x": raw(rb(32)), "y": raw(rb(32))},
		"browser":            device,
		"mobile":             device,
		"tachyon_token":      rb(row.tokenBytes),
		"tachyon_expiry":     "2026-11-28T18:00:00.123456789Z",
		"tachyon_ttl":        86400000000,
		"web_encryption_key": rb(32),
		"session_id":         "0f8fad5b-d9cb-469f-a165-70867728950e",
		"dest_reg_id":        "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		"dest_phone_id":      1234567890123,
		"pairing_id":         "16fd2706-8baf-433b-82eb-8c7fada847da",
		"cookies":            jar,
	})
	if err != nil {
		t.Fatal(err)
	}
	return blob
}

// worstBoundLen saves gaiaSizeDraws sessions through a bound store and
// returns the longest stored value (0 if one was refused as too large).
func worstBoundLen(t *testing.T, row gaiaSizeRow) (worst int, fits bool) {
	t.Helper()
	binding := make([]byte, bindingBytes)
	for i := range binding {
		binding[i] = byte(i + 1)
	}
	for seed := range uint64(gaiaSizeDraws) {
		backend := newFakeBackend()
		s := newBoundKeyringSecretStore(backend, binding)
		err := s.Save(gaiaAuthData(t, row, seed))
		if errors.Is(err, ErrTooLarge) {
			return 0, false
		}
		if err != nil {
			t.Fatalf("%s: save failed for another reason than size: %v", row, err)
		}
		stored, _ := backend.get(config.KeychainService, s.account)
		worst = max(worst, len(stored))
	}
	return worst, true
}

func margin(stored, limit int) float64 { return float64(limit-stored) / float64(limit) }

func TestGaiaBoundSessionFitsTheKeychainCap(t *testing.T) {
	rows := []gaiaSizeRow{
		{300, false}, {300, true}, {1024, false}, {1024, true}, {4096, false}, {4096, true},
	}
	worst := map[gaiaSizeRow]int{}
	for _, row := range rows {
		stored, fits := worstBoundLen(t, row)
		if !fits {
			t.Logf("%s: over the %s cap of %d (ErrTooLarge)", row, runtime.GOOS, maxStoredLen)
			continue
		}
		worst[row] = stored
		command := base64.StdEncoding.EncodedLen(stored) + darwinCommandText
		t.Logf("%s: stored %d of %d (%s, margin %.1f%%); darwin margin %.1f%%, command ~%d of %d",
			row, stored, maxStoredLen, runtime.GOOS, 100*margin(stored, maxStoredLen),
			100*margin(stored, darwinStoredCap), command, darwinCommandLimit)
	}
	mustFit := func(row gaiaSizeRow, minMargin float64) {
		t.Helper()
		stored, ok := worst[row]
		if !ok {
			t.Fatalf("%s does not fit the %d cap", row, maxStoredLen)
		}
		if m := margin(stored, maxStoredLen); m < minMargin {
			t.Fatalf("%s: stored %d leaves %.1f%% of the %d cap, want at least %.0f%%",
				row, stored, 100*m, maxStoredLen, 100*minMargin)
		}
	}
	if runtime.GOOS == "darwin" {
		// /usr/bin/security until the signed macOS release (ADR §3.9 as
		// amended for #41): a QR-sized token with the pasted jar still fits.
		mustFit(gaiaSizeRow{300, false}, 0)
		mustFit(gaiaSizeRow{300, true}, 0) // the jar Google rotates within minutes
		return
	}
	mustFit(gaiaSizeRow{1024, true}, gaiaMinMargin)
	mustFit(gaiaSizeRow{4096, true}, 0) // headroom evidence
}
