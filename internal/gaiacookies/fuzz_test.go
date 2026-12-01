package gaiacookies

import (
	"bytes"
	"slices"
	"testing"

	"messages-native/internal/config"
)

// FuzzParse (§14.3): Parse never panics, never keeps a name outside the
// allow-list or a value that fails the cookie rules, never changes the paste,
// returns only sentinel errors, and reports only required names as missing.
func FuzzParse(f *testing.F) {
	header := cookieHeader("NID=CANARY-x")
	for _, seed := range []string{
		"",
		"curl 'x' -H 'Cookie: " + header + "'",
		"curl 'x' -b '" + header + "'",
		"curl 'x' -b $'" + header + "'",
		"curl \"x\" -H \"cookie: " + header + "\"",
		"curl ^\"x^\" -b ^\"" + header + "^\"",
		"curl ^\"x^\" -H ^\"Cookie: SID=a^^b^\"",
		"curl 'x' -b $'AEC=a\\'b; SID=x' -H 'Cookie: SID=y'",
		jsonPaste(""),
		`{"SID":"\u0000","HSID":"a\"b"}`,
		`{"SID":1}`,
		`[`,
		"-b '';-b\"\"",
		"\xef\xbb\xbf{}",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, paste []byte) {
		before := bytes.Clone(paste)
		cookies, missing, err := Parse(paste)
		if !bytes.Equal(paste, before) {
			t.Fatal("Parse changed the paste")
		}
		if err != nil {
			if !isSentinel(err) {
				t.Fatalf("non-sentinel error %T", err)
			}
			if cookies.Len() != 0 || missing != nil {
				t.Fatal("an error came with cookies or names")
			}
			return
		}
		allowed := config.GaiaCookieNames()
		required := allowed[:config.GaiaRequiredCookieCount]
		kept := cookies.Reveal()
		for name, value := range kept {
			if !slices.Contains(allowed, name) {
				t.Fatalf("kept a name outside the allow-list (%d bytes)", len(name))
			}
			if !validValue([]byte(value)) {
				t.Fatalf("kept an invalid value for %s", name)
			}
		}
		for _, name := range missing {
			if !slices.Contains(required, name) {
				t.Fatalf("reported %s missing, which is not required", name)
			}
			if _, ok := kept[name]; ok {
				t.Fatalf("reported %s missing, but it was kept", name)
			}
		}
		for _, name := range required {
			_, ok := kept[name]
			if ok == slices.Contains(missing, name) {
				t.Fatalf("%s is neither kept nor missing, or both", name)
			}
		}
	})
}
