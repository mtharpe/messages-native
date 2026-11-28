package theme

import (
	"testing"

	"fyne.io/fyne/v2/test"
	fynetheme "fyne.io/fyne/v2/theme"
)

func TestVariantsDiffer(t *testing.T) {
	th := New()
	for name := range lightPalette {
		if _, ok := darkPalette[name]; !ok {
			t.Errorf("%s missing from the dark palette", name)
		}
	}
	light := th.Color(fynetheme.ColorNameBackground, fynetheme.VariantLight)
	dark := th.Color(fynetheme.ColorNameBackground, fynetheme.VariantDark)
	if light == dark {
		t.Fatal("light and dark backgrounds must differ")
	}
}

func TestFallsBackToDefault(t *testing.T) {
	test.NewTempApp(t)
	th := New()
	name := fynetheme.ColorNameHyperlink
	want := fynetheme.DefaultTheme().Color(name, fynetheme.VariantLight)
	if got := th.Color(name, fynetheme.VariantLight); got != want {
		t.Fatalf("unmapped colour = %v, want the Fyne default %v", got, want)
	}
	if th.Size(SizeNameAvatar) != sizes[SizeNameAvatar] {
		t.Fatal("custom size not served")
	}
}
