package theme

import (
	"image/color"

	"fyne.io/fyne/v2"
	fynetheme "fyne.io/fyne/v2/theme"
)

// Theme implements fyne.Theme. The variant passed by Fyne follows the system
// light/dark setting, so nothing here reads the OS directly.
type Theme struct{}

var _ fyne.Theme = Theme{}

// New returns the Messages Native theme.
func New() fyne.Theme { return Theme{} }

// Color returns our palette value, or the Fyne default for names we leave alone.
func (Theme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	p := lightPalette
	if variant == fynetheme.VariantDark {
		p = darkPalette
	}
	if c, ok := p[name]; ok {
		return c
	}
	return fynetheme.DefaultTheme().Color(name, variant)
}

// Font keeps the Fyne default font (no proprietary fonts).
func (Theme) Font(style fyne.TextStyle) fyne.Resource {
	return fynetheme.DefaultTheme().Font(style)
}

// Icon keeps the Fyne default icons.
func (Theme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return fynetheme.DefaultTheme().Icon(name)
}

// Size returns our sizes, or the Fyne default.
func (Theme) Size(name fyne.ThemeSizeName) float32 {
	if s, ok := sizes[name]; ok {
		return s
	}
	return fynetheme.DefaultTheme().Size(name)
}

// ColorOf resolves a colour of the current app theme and variant, for widgets
// that paint canvas objects themselves.
func ColorOf(name fyne.ThemeColorName) color.Color {
	return fynetheme.Color(name)
}

// SizeOf resolves a size of the current app theme.
func SizeOf(name fyne.ThemeSizeName) float32 {
	return fynetheme.Size(name)
}
