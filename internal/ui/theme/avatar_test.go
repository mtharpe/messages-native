package theme

import "testing"

func TestInitials(t *testing.T) {
	cases := map[string]string{
		"Alex Example":    "AE",
		"book club group": "BC",
		"Zoë":             "Z",
		"+1 555 0100":     fallbackInitial,
		"":                fallbackInitial,
		"  émile  zola ":  "ÉZ",
		"(Work) Team":     "WT",
	}
	for name, want := range cases {
		if got := Initials(name); got != want {
			t.Errorf("Initials(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestAvatarColorIsStable(t *testing.T) {
	if AvatarColor("conv-1") != AvatarColor("conv-1") {
		t.Fatal("same ID must give the same colour")
	}
	seen := map[any]bool{}
	for _, id := range []string{"conv-1", "conv-2", "conv-3", "conv-4", "conv-5"} {
		seen[AvatarColor(id)] = true
	}
	if len(seen) < 2 {
		t.Fatal("different IDs should spread over the palette")
	}
}
