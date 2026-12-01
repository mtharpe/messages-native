package gaiacookies

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"messages-native/internal/config"
)

// Fake values only (R-GA-10): never a real cookie, HAR or spike fixture.
// canary must never appear in an error or a formatted value.
const canary = "CANARY-SID-c00k1e"

var fakeCookies = map[string]string{
	"SID":              canary,
	"HSID":             "CANARY-HSID-222",
	"SSID":             "CANARY-SSID-333",
	"OSID":             "CANARY-OSID-444",
	"APISID":           "CANARY-APISID-555/x",
	"SAPISID":          "CANARY-SAPISID-666/y",
	"__Secure-1PSIDTS": "sidts-CANARY-777_z",
}

func cookieHeader(extra string) string {
	parts := []string{extra}
	for _, name := range config.GaiaCookieNames() {
		parts = append(parts, name+"="+fakeCookies[name])
	}
	return strings.Join(parts, "; ")
}

func jsonPaste(extra string) string {
	var b strings.Builder
	b.WriteString("{")
	for _, name := range config.GaiaCookieNames() {
		fmt.Fprintf(&b, "%q:%q,", name, fakeCookies[name])
	}
	b.WriteString(extra)
	b.WriteString(`"NID":"CANARY-NID-dropped"}`)
	return b.String()
}

func mustParse(t *testing.T, text string) (map[string]string, []string) {
	t.Helper()
	cookies, missing, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cookies.Reveal(), missing
}

func assertAllKept(t *testing.T, got map[string]string, missing []string) {
	t.Helper()
	if len(missing) != 0 {
		t.Fatalf("missing = %v, want none", missing)
	}
	if len(got) != len(fakeCookies) {
		t.Fatalf("kept %d cookies, want %d", len(got), len(fakeCookies))
	}
	for name, want := range fakeCookies {
		if got[name] != want {
			t.Fatalf("cookie %s not parsed", name)
		}
	}
}

func TestParseAcceptsEveryCopyAsCurlVariantAndJSON(t *testing.T) {
	header := cookieHeader("NID=CANARY-NID-dropped")
	caretHeader := strings.ReplaceAll(header, "/", "^/") // cmd escapes some bytes with ^
	cases := map[string]string{
		"firefox":     "curl 'https://messages.google.com/web/config' \\\n  -H 'Accept: */*' \\\n  -H 'Cookie: " + header + "' \\\n  -H 'TE: trailers'\n\n",
		"firefox-lc":  "curl 'https://messages.google.com/web/config' --header 'cookie: " + header + "'",
		"chrome":      "curl 'https://messages.google.com/web/config' \\\n  -H 'accept: */*' \\\n  -b '" + header + "' \\\n  -H 'user-agent: x'",
		"chrome-long": "curl 'https://messages.google.com/web/config' --cookie '" + header + "'",
		"dollar":      "curl 'https://messages.google.com/web/config' -b $'" + header + "'",
		"windows":     "curl \"https://messages.google.com/web/config\" -H \"cookie: " + header + "\"",
		"windows-b":   "curl \"https://messages.google.com/web/config\" -b \"" + header + "\"",
		"cmd":         "curl ^\"https://messages.google.com/web/config^\" ^\n  -H ^\"accept: */*^\" ^\n  -b ^\"" + caretHeader + "^\" ^\n  --compressed",
		"cmd-header":  "curl ^\"https://messages.google.com/web/config^\" -H ^\"Cookie: " + caretHeader + "^\"",
		"json":        jsonPaste(""),
		"json-bom":    "\xef\xbb\xbf  " + jsonPaste("") + "\n",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			got, missing := mustParse(t, text)
			assertAllKept(t, got, missing)
			if _, ok := got["NID"]; ok {
				t.Fatal("a cookie outside the allow-list was kept")
			}
		})
	}
}

func TestParseReportsMissingRequiredByNameOnly(t *testing.T) {
	got, missing := mustParse(t, "curl 'x' -H 'Cookie: SID=CANARY-a1; HSID=CANARY-b2; __Secure-1PSIDTS=CANARY-c3'")
	if strings.Join(missing, ",") != "SSID,OSID,APISID,SAPISID" {
		t.Fatalf("missing = %v", missing)
	}
	if len(got) != 3 {
		t.Fatalf("kept %d, want 3", len(got))
	}
}

func TestParseOptionalCookieIsNeverReportedMissing(t *testing.T) {
	header := cookieHeader("")
	header = strings.Replace(header, "__Secure-1PSIDTS="+fakeCookies["__Secure-1PSIDTS"], "", 1)
	got, missing := mustParse(t, "curl 'x' -b '"+header+"'")
	if len(missing) != 0 || len(got) != config.GaiaRequiredCookieCount {
		t.Fatalf("kept %d, missing %v", len(got), missing)
	}
}

func TestParseWithNoAllowListedCookieListsEveryRequiredName(t *testing.T) {
	got, missing := mustParse(t, "curl 'x' -b 'NID=CANARY-1; AEC=CANARY-2'")
	if len(got) != 0 {
		t.Fatalf("kept %d cookies, want 0", len(got))
	}
	if strings.Join(missing, ",") != strings.Join(config.GaiaCookieNames()[:config.GaiaRequiredCookieCount], ",") {
		t.Fatalf("missing = %v", missing)
	}
}

func TestParseFirstOccurrenceInAHeaderWins(t *testing.T) {
	got, _ := mustParse(t, "curl 'x' -H 'Cookie: SID=CANARY-first; SID=CANARY-second' -b 'SID=CANARY-third'")
	if got["SID"] != "CANARY-first" {
		t.Fatal("a later SID replaced the first one")
	}
}

func TestParseDropsOversizedAndMalformedValues(t *testing.T) {
	cases := map[string]string{
		"oversized":   strings.Repeat("a", config.GaiaMaxCookieValueBytes+1),
		"space":       "CANARY with space",
		"control":     "CANARY\x01ctl",
		"quote":       `CANARY"q`,
		"comma":       "CANARY,c",
		"backslash":   `CANARY\b`,
		"non-ascii":   "CANARYé",
		"delete-byte": "CANARY\x7f",
	}
	for name, value := range cases {
		t.Run(name+"/json", func(t *testing.T) {
			quoted, _ := json.Marshal(value)
			text := `{"SID":` + string(quoted) + `,"HSID":"CANARY-ok"}`
			got, missing := mustParse(t, text)
			if _, ok := got["SID"]; ok {
				t.Fatal("a bad value was kept")
			}
			if got["HSID"] != "CANARY-ok" || missing[0] != "SID" {
				t.Fatalf("missing = %v", missing)
			}
		})
	}
	// In a header, ';' ends the value, and the quote ends the argument; only
	// the bytes a header can carry are tested there.
	for _, name := range []string{"oversized", "control", "non-ascii", "delete-byte", "backslash"} {
		t.Run(name+"/curl", func(t *testing.T) {
			got, _ := mustParse(t, "curl 'x' -b 'SID="+cases[name]+"; HSID=CANARY-ok'")
			if _, ok := got["SID"]; ok {
				t.Fatal("a bad value was kept")
			}
			if got["HSID"] != "CANARY-ok" {
				t.Fatal("the good cookie was lost")
			}
		})
	}
}

func TestParseKeepsAValueAtTheCap(t *testing.T) {
	value := strings.Repeat("a", config.GaiaMaxCookieValueBytes)
	got, _ := mustParse(t, "curl 'x' -b 'SID="+value+"'")
	if got["SID"] != value {
		t.Fatal("a value exactly at the cap was dropped")
	}
}

func TestParseSizeCap(t *testing.T) {
	base := "curl 'x' -b '" + cookieHeader("") + "'"
	atCap := base + strings.Repeat(" ", config.GaiaMaxPasteBytes-len(base))
	got, missing := mustParse(t, atCap)
	assertAllKept(t, got, missing)

	cookies, missing, err := Parse([]byte(atCap + " "))
	if !errors.Is(err, ErrTooLarge) || cookies.Len() != 0 || missing != nil {
		t.Fatalf("over the cap: err=%v len=%d missing=%v", err, cookies.Len(), missing)
	}
}

func TestParseRejections(t *testing.T) {
	cases := map[string]struct {
		text string
		want error
	}{
		"empty":            {"", ErrEmpty},
		"blank":            {" \n\t ", ErrEmpty},
		"bom only":         {"\xef\xbb\xbf", ErrEmpty},
		"no cookie arg":    {"curl 'x' -H 'Accept: " + canary + "'", ErrNoCookieHeader},
		"plain text":       {canary, ErrNoCookieHeader},
		"cookie file":      {"curl 'x' -b cookies.txt", ErrNoCookieHeader},
		"bad json":         {`{"SID": ` + canary + `}`, ErrNotJSONObject},
		"json number":      {`{"SID":"` + canary + `","HSID":7}`, ErrNotJSONObject},
		"json nested":      {`{"SID":{"v":"` + canary + `"}}`, ErrNotJSONObject},
		"json null value":  {`{"SID":null}`, ErrNotJSONObject},
		"json array":       {`[{"name":"SID","value":"` + canary + `"}]`, ErrNotJSONObject},
		"json trailing":    {`{"SID":"` + canary + `"} {"x":"y"}`, ErrNotJSONObject},
		"json unterminate": {`{"SID":"` + canary, ErrNotJSONObject},
		"json null":        {`null`, ErrNoCookieHeader},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cookies, missing, err := Parse([]byte(tc.text))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if cookies.Len() != 0 || missing != nil {
				t.Fatal("a rejected paste returned cookies or names")
			}
		})
	}
}

func TestParseErrorsNeverQuoteTheInput(t *testing.T) {
	for _, text := range []string{
		"curl 'x' -H 'Accept: " + canary + "'",
		`{"SID": ` + canary + `}`,
		`{"SID":"` + canary + `","x":1}`,
		canary,
		canary + strings.Repeat("x", config.GaiaMaxPasteBytes),
	} {
		_, _, err := Parse([]byte(text))
		if err == nil {
			t.Fatalf("expected an error for a %d-byte paste", len(text))
		}
		if !isSentinel(err) {
			t.Fatalf("Parse returned a non-sentinel error of type %T", err)
		}
		if strings.Contains(err.Error(), "CANARY") || strings.Contains(fmt.Sprintf("%+v", err), "CANARY") {
			t.Fatal("an error quotes the input")
		}
	}
}

func TestParsedCookiesNeverFormatTheirValues(t *testing.T) {
	cookies, _, err := Parse([]byte(jsonPaste("")))
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		if strings.Contains(fmt.Sprintf(verb, cookies), "CANARY") {
			t.Fatalf("%s prints a cookie value", verb)
		}
	}
}

// The caller zeroes the paste right after Parse (§14.3). Parse must neither
// change it nor keep a slice of it: the kept values must survive the zeroing.
func TestParseNeitherChangesNorKeepsThePaste(t *testing.T) {
	for _, text := range []string{
		"curl 'x' -b '" + cookieHeader("") + "'",
		"curl ^\"x^\" -b ^\"" + strings.ReplaceAll(cookieHeader(""), "/", "^/") + "^\"",
		jsonPaste(""),
	} {
		paste := []byte(text)
		before := bytes.Clone(paste)
		cookies, missing, err := Parse(paste)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(paste, before) {
			t.Fatal("Parse changed the paste")
		}
		clear(paste)
		assertAllKept(t, cookies.Reveal(), missing)
	}
}

func TestClearDropsTheParsedCookies(t *testing.T) {
	cookies, _, err := Parse([]byte(jsonPaste("")))
	if err != nil {
		t.Fatal(err)
	}
	revealed := cookies.Reveal()
	cookies.Clear()
	if cookies.Len() != 0 || len(revealed) != 0 {
		t.Fatal("Clear left cookies behind")
	}
}

func TestAllowListMatchesTheSpec(t *testing.T) {
	want := "SID,HSID,SSID,OSID,APISID,SAPISID,__Secure-1PSIDTS"
	if got := strings.Join(config.GaiaCookieNames(), ","); got != want {
		t.Fatalf("allow-list = %s, want %s", got, want)
	}
	names := config.GaiaCookieNames()
	names[0] = "NID"
	if config.GaiaCookieNames()[0] != "SID" {
		t.Fatal("a caller changed the config allow-list")
	}
}

func isSentinel(err error) bool {
	for _, sentinel := range []error{ErrEmpty, ErrTooLarge, ErrNotJSONObject, ErrNoCookieHeader} {
		if err == sentinel {
			return true
		}
	}
	return false
}

// Review nit 1: the arguments are read in the order they appear in the paste,
// whatever their kind.
func TestParseFirstArgumentInThePasteWins(t *testing.T) {
	got, _ := mustParse(t, "curl 'x' -b 'SID=CANARY-from-b' -H 'Cookie: SID=CANARY-from-H'")
	if got["SID"] != "CANARY-from-b" {
		t.Fatal("a later -H replaced the earlier -b")
	}
	got, _ = mustParse(t, "curl 'x' -H 'Cookie: SID=CANARY-from-H' -b 'SID=CANARY-from-b'")
	if got["SID"] != "CANARY-from-H" {
		t.Fatal("a later -b replaced the earlier -H")
	}
}

// Review nit 2: in bash $'…', a quote inside another cookie is written \' and
// must not end the argument.
func TestParseDollarQuotingSkipsEscapedQuotes(t *testing.T) {
	for _, text := range []string{
		"curl 'x' -b $'AEC=a\\'b; " + cookieHeader("") + "'",
		"curl 'x' -H $'Cookie: AEC=a\\'b; " + cookieHeader("") + "'",
	} {
		got, missing := mustParse(t, text)
		assertAllKept(t, got, missing)
	}
}

// Review nit 3: an escaped JSON value is dropped rather than decoded, so no
// rejected value is ever turned into a string.
func TestParseDropsEscapedJSONValues(t *testing.T) {
	got, missing := mustParse(t, `{"SID":"CANARY`+"\\"+`u002dA","HSID":"CANARY-ok"}`)
	if _, ok := got["SID"]; ok || got["HSID"] != "CANARY-ok" || missing[0] != "SID" {
		t.Fatalf("kept %d, missing %v", len(got), missing)
	}
}

// Review nit 4: the flag is case-sensitive; -h is curl's help flag.
func TestParseIgnoresLowercaseH(t *testing.T) {
	if _, _, err := Parse([]byte("curl 'x' -h 'Cookie: SID=CANARY-1'")); !errors.Is(err, ErrNoCookieHeader) {
		t.Fatalf("err = %v", err)
	}
}
