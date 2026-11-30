package ui

import (
	"image"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"

	mntheme "messages-native/internal/ui/theme"
)

// avatarTextRatio is the initials' font size relative to the diameter.
const avatarTextRatio = 0.4

// avatar is a contact photo when the backend has one, otherwise a coloured
// circle with initials. The photo is an image.Image the backend decoded
// from our own re-encoded JPEG (internal/avatar, docs/architecture.md §13.3):
// Fyne is never handed image bytes, so it never decodes anything.
type avatar struct {
	widget.BaseWidget
	initials string
	fill     color.Color
	photo    image.Image        // nil: initials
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

// setPhoto shows img, or the initials when img is nil.
func (a *avatar) setPhoto(img image.Image) {
	if img == a.photo {
		return
	}
	a.photo = img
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

// avatarRenderer draws the initials, and the photo through one canvas.Image
// created the first time a photo is shown and reused for every later one,
// so a list row that never shows a photo costs no image at all.
type avatarRenderer struct {
	owner  *avatar
	circle *canvas.Circle
	text   *canvas.Text
	photo  *canvas.Image // nil until the first photo
}

func (r *avatarRenderer) Layout(size fyne.Size) {
	d := min(size.Width, size.Height)
	pos := fyne.NewPos((size.Width-d)/2, (size.Height-d)/2)
	if r.photo != nil {
		r.photo.Resize(fyne.NewSquareSize(d))
		r.photo.Move(pos)
		r.photo.CornerRadius = d / 2 // round, like the initials circle
	}
	r.circle.Resize(fyne.NewSquareSize(d))
	r.circle.Move(pos)
	r.text.TextSize = d * avatarTextRatio
	ts := r.text.MinSize()
	r.text.Resize(fyne.NewSize(d, ts.Height))
	r.text.Move(fyne.NewPos(pos.X, pos.Y+(d-ts.Height)/2))
}

func (r *avatarRenderer) MinSize() fyne.Size { return r.owner.MinSize() }
func (r *avatarRenderer) Destroy()           {}

func (r *avatarRenderer) Objects() []fyne.CanvasObject {
	if r.photo == nil {
		return []fyne.CanvasObject{r.circle, r.text}
	}
	return []fyne.CanvasObject{r.circle, r.text, r.photo}
}

func (r *avatarRenderer) Refresh() {
	r.circle.FillColor = r.owner.fill
	r.text.Text = r.owner.initials
	r.text.Color = mntheme.ColorOf(mntheme.ColorNameAvatarText)
	r.refreshPhoto()
	r.circle.Refresh()
	r.text.Refresh()
}

// refreshPhoto shows the owner's photo over the initials, or hides it and
// drops the reference so the decoded image can be collected.
func (r *avatarRenderer) refreshPhoto() {
	img := r.owner.photo
	hasPhoto := img != nil
	r.circle.Hidden, r.text.Hidden = hasPhoto, hasPhoto
	if !hasPhoto {
		if r.photo != nil && r.photo.Image != nil {
			r.photo.Image = nil
			r.photo.Hide()
		}
		return
	}
	if r.photo == nil {
		r.photo = canvas.NewImageFromImage(nil)
		r.photo.ScaleMode = canvas.ImageScaleSmooth
		r.photo.FillMode = canvas.ImageFillStretch // the thumbnail is square
		r.Layout(r.owner.Size())
	}
	r.photo.Image = img
	r.photo.Show()
	r.photo.Refresh()
}
