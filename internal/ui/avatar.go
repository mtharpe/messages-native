package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"

	mntheme "messages-native/internal/ui/theme"
)

// avatarTextRatio is the initials' font size relative to the diameter.
const avatarTextRatio = 0.4

// avatar is a coloured circle with initials, generated locally: no image is
// ever fetched (docs/architecture.md §4).
type avatar struct {
	widget.BaseWidget
	initials string
	fill     color.Color
	sizeName fyne.ThemeSizeName // diameter
}

func newAvatar() *avatar { return newAvatarSized(mntheme.SizeNameAvatar) }

// newAvatarSized is an avatar whose diameter is the theme size sizeName.
func newAvatarSized(sizeName fyne.ThemeSizeName) *avatar {
	a := &avatar{sizeName: sizeName}
	a.ExtendBaseWidget(a)
	return a
}

// set shows the conversation's initials and colour.
func (a *avatar) set(convID, name string) {
	initials, fill := mntheme.Initials(name), mntheme.AvatarColor(convID)
	if initials == a.initials && fill == a.fill {
		return
	}
	a.initials, a.fill = initials, fill
	a.Refresh()
}

func (a *avatar) MinSize() fyne.Size {
	return fyne.NewSquareSize(mntheme.SizeOf(a.sizeName))
}

func (a *avatar) CreateRenderer() fyne.WidgetRenderer {
	r := &avatarRenderer{owner: a, circle: canvas.NewCircle(nil), text: canvas.NewText("", nil)}
	r.text.TextStyle = fyne.TextStyle{Bold: true}
	r.text.Alignment = fyne.TextAlignCenter
	r.Refresh()
	return r
}

type avatarRenderer struct {
	owner  *avatar
	circle *canvas.Circle
	text   *canvas.Text
}

func (r *avatarRenderer) Layout(size fyne.Size) {
	d := min(size.Width, size.Height)
	pos := fyne.NewPos((size.Width-d)/2, (size.Height-d)/2)
	r.circle.Resize(fyne.NewSquareSize(d))
	r.circle.Move(pos)
	r.text.TextSize = d * avatarTextRatio
	ts := r.text.MinSize()
	r.text.Resize(fyne.NewSize(d, ts.Height))
	r.text.Move(fyne.NewPos(pos.X, pos.Y+(d-ts.Height)/2))
}

func (r *avatarRenderer) MinSize() fyne.Size           { return r.owner.MinSize() }
func (r *avatarRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.circle, r.text} }
func (r *avatarRenderer) Destroy()                     {}

func (r *avatarRenderer) Refresh() {
	r.circle.FillColor = r.owner.fill
	r.text.Text = r.owner.initials
	r.text.Color = mntheme.ColorOf(mntheme.ColorNameAvatarText)
	r.circle.Refresh()
	r.text.Refresh()
}
