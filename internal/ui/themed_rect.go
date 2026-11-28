package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"

	mntheme "messages-native/internal/ui/theme"
)

// themedRect is a rounded rectangle whose fill is a theme colour name, so it
// follows light/dark switches (Fyne refreshes widgets on a theme change).
type themedRect struct {
	widget.BaseWidget
	colorName  fyne.ThemeColorName
	radiusName fyne.ThemeSizeName // empty: square corners
	strokeName fyne.ThemeColorName
}

func newThemedRect(colorName fyne.ThemeColorName, radiusName fyne.ThemeSizeName) *themedRect {
	r := &themedRect{colorName: colorName, radiusName: radiusName}
	r.ExtendBaseWidget(r)
	return r
}

// setColors changes the fill and the outline (empty: none).
func (r *themedRect) setColors(fill, stroke fyne.ThemeColorName) {
	if r.colorName == fill && r.strokeName == stroke {
		return
	}
	r.colorName, r.strokeName = fill, stroke
	r.Refresh()
}

func (r *themedRect) CreateRenderer() fyne.WidgetRenderer {
	rect := canvas.NewRectangle(nil)
	rr := &themedRectRenderer{owner: r, rect: rect}
	rr.Refresh()
	return rr
}

type themedRectRenderer struct {
	owner *themedRect
	rect  *canvas.Rectangle
}

// strokeWidth is the outline of a failed bubble.
const strokeWidth = 1.5

func (r *themedRectRenderer) Layout(size fyne.Size)        { r.rect.Resize(size) }
func (r *themedRectRenderer) MinSize() fyne.Size           { return fyne.Size{} }
func (r *themedRectRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.rect} }
func (r *themedRectRenderer) Destroy()                     {}

func (r *themedRectRenderer) Refresh() {
	r.rect.FillColor = mntheme.ColorOf(r.owner.colorName)
	r.rect.CornerRadius = 0
	if r.owner.radiusName != "" {
		r.rect.CornerRadius = mntheme.SizeOf(r.owner.radiusName)
	}
	r.rect.StrokeWidth = 0
	if r.owner.strokeName != "" {
		r.rect.StrokeColor = mntheme.ColorOf(r.owner.strokeName)
		r.rect.StrokeWidth = strokeWidth
	}
	r.rect.Refresh()
}
