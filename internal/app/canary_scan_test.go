package app

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// canaryForms returns the byte strings that betray value in a file or an
// output (R-GA-10): the raw value, its URL encodings, its hex, and its
// base64 in both alphabets. A value inside a larger base64 run is encoded at
// one of three byte alignments, so each alignment gives the characters that
// only value's bits decide, cut where a neighbour byte could change them.
func canaryForms(value string) map[string][]byte {
	forms := map[string][]byte{
		"raw":          []byte(value),
		"query-escape": []byte(url.QueryEscape(value)),
		"path-escape":  []byte(url.PathEscape(value)),
		"hex":          []byte(hex.EncodeToString([]byte(value))),
	}
	encodings := map[string]*base64.Encoding{"base64": base64.RawStdEncoding, "base64url": base64.RawURLEncoding}
	for name, enc := range encodings {
		for align := range 3 {
			data := append(make([]byte, align), value...)
			encoded := enc.EncodeToString(data)
			first := (8*align + 5) / 6           // first char decided by value alone
			last := 8 * (align + len(value)) / 6 // chars before this one end inside value
			forms[name+"@"+string(rune('0'+align))] = []byte(encoded[first:last])
		}
	}
	return forms
}

// canaryLeak is one canary form found somewhere it must not be.
type canaryLeak struct{ where, canary, form string }

// findCanaries reports every form of every canary in data. Only names are
// reported, never the bytes around a hit.
func findCanaries(where string, data []byte, canaries map[string]string) []canaryLeak {
	var leaks []canaryLeak
	for name, value := range canaries {
		for form, needle := range canaryForms(value) {
			if bytes.Contains(data, needle) {
				leaks = append(leaks, canaryLeak{where: where, canary: name, form: form})
			}
		}
	}
	return leaks
}

// scanTree reads every regular file under root (symlinks are not followed)
// and reports the canaries found, by path relative to root.
func scanTree(t *testing.T, root string, canaries map[string]string) (leaks []canaryLeak, files int) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		files++
		leaks = append(leaks, findCanaries(rel, data, canaries)...)
		return nil
	})
	if err != nil {
		t.Fatalf("scan %s: %v", root, err)
	}
	return leaks, files
}

func failOnLeaks(t *testing.T, leaks []canaryLeak) {
	t.Helper()
	for _, l := range leaks {
		t.Errorf("cookie canary %s found in %s (%s)", l.canary, l.where, l.form)
	}
}

// The scanner's own proof: a canary planted in each encoding, inside other
// bytes at every alignment, is found; a clean tree is clean.
func TestCanaryScanFindsEveryEncoding(t *testing.T) {
	canaries := map[string]string{"SAPISID": "CANARY-GAIA-SAPISID/a+b=c"}
	value := canaries["SAPISID"]
	planted := map[string][]byte{
		"raw.log":      []byte("x " + value + " y"),
		"query.txt":    []byte("a=" + url.QueryEscape(value) + "&b=1"),
		"path.txt":     []byte("/p/" + url.PathEscape(value) + "/q"),
		"hex.bin":      []byte(hex.EncodeToString([]byte("z" + value + "z"))),
		"b64-0.json":   []byte(`{"v":"` + base64.StdEncoding.EncodeToString([]byte(value+"tail")) + `"}`),
		"b64-1.json":   []byte(base64.StdEncoding.EncodeToString([]byte("1" + value + "tail"))),
		"b64-2.json":   []byte(base64.StdEncoding.EncodeToString([]byte("12" + value + "tail"))),
		"b64url-1.txt": []byte(base64.URLEncoding.EncodeToString([]byte("1" + value))),
		"b64url-2.txt": []byte(base64.RawURLEncoding.EncodeToString([]byte("12" + value))),
	}
	root := t.TempDir()
	for name, data := range planted {
		must(t, os.MkdirAll(filepath.Join(root, "d"), 0o700))
		must(t, os.WriteFile(filepath.Join(root, "d", name), data, 0o600))
	}
	leaks, files := scanTree(t, root, canaries)
	found := map[string]bool{}
	for _, l := range leaks {
		found[filepath.Base(l.where)] = true
	}
	for name := range planted {
		if !found[name] {
			t.Errorf("the scan missed the canary planted in %s", name)
		}
	}
	if files != len(planted) {
		t.Fatalf("scanned %d files, want %d", files, len(planted))
	}
	clean := t.TempDir()
	must(t, os.WriteFile(filepath.Join(clean, "f"), []byte("CANARY-GAIA-other value"), 0o600))
	if leaks, _ := scanTree(t, clean, canaries); len(leaks) != 0 {
		t.Fatalf("false positive: %+v", leaks)
	}
}
