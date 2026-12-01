package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"messages-native/internal/ui/emoji"
)

// libgmModule is the module whose emoji lists TestEmojiListsMatchLibgm reads.
const libgmModule = "go.mau.fi/mautrix-gmessages"

// libgmEmojis is every emoji libgm can ask the user to tap: the V0 list and
// the V1 additions (V1 is V0 minus a few, plus those).
func libgmEmojis() []string {
	var all []string
	for _, e := range slices.Concat(libgmEmojisV0, libgmEmojisAddedV1) {
		if !slices.Contains(all, e) {
			all = append(all, e)
		}
	}
	return all
}

// Every emoji libgm can send has a bundled picture, so none is drawn as a
// box (ADR §14.6, a MUST): Fyne's own emoji font lacks about a quarter of
// them, and splits the ZWJ ones (the lime, the phoenix) in two.
func TestEveryPairingEmojiHasABundledPicture(t *testing.T) {
	all := libgmEmojis()
	if len(all) < 300 {
		t.Fatalf("only %d emoji in the lists: the copy is broken", len(all))
	}
	for _, e := range all {
		if !validPairingEmoji(e) {
			t.Errorf("%q (%U) would be refused by validPairingEmoji", e, []rune(e))
		}
		img := emoji.Picture(e)
		if img == nil {
			t.Errorf("no bundled picture for %q (%U): add Noto's 128 px PNG to internal/ui/emoji/noto", e, []rune(e))
			continue
		}
		if b := img.Bounds(); b.Dx() < pairingEmojiSize || b.Dy() < pairingEmojiSize {
			t.Errorf("%q picture is %v, smaller than it is drawn", e, b)
		}
	}
	if !emoji.Has("🦊\uFE0F") || emoji.Has("not an emoji") {
		t.Fatal("VS16 must not change the picture, and text has none")
	}
}

// The copied lists must stay what libgm sends: this reads libgm's source in
// the module cache and fails after an upgrade that changes them.
func TestEmojiListsMatchLibgm(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", libgmModule).Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || dir == "" {
		t.Skipf("libgm source not available: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "pkg", "libgm", "pair_google.go"))
	if err != nil {
		t.Skipf("libgm source not readable: %v", err)
	}
	for name, want := range map[string][]string{
		`pairingEmojisV0 = \[\]string\{(.*?)\}`:              libgmEmojisV0,
		`pairingEmojisAddedV1 := \[\]string\{(.*?)\}`:        libgmEmojisAddedV1,
		`pairingEmojisRemovedV1 := .*?\(\[\]string\{(.*?)\}`: libgmEmojisRemovedV1,
	} {
		m := regexp.MustCompile(name).FindSubmatch(src)
		if m == nil {
			t.Fatalf("libgm no longer declares %s: re-check the pairing emoji", name)
		}
		got := regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(string(m[1]), -1)
		var list []string
		for _, g := range got {
			list = append(list, g[1])
		}
		if !slices.Equal(list, want) {
			t.Fatalf("libgm's %s changed: update gaia_emoji_list_test.go and the bundled pictures", name)
		}
	}
}
