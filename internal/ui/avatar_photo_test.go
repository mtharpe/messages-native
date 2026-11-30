package ui

import (
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

// photoDelayNever keeps preview photos "loading" for the whole test.
const photoDelayNever = time.Hour

func avatarRendererOf(a *avatar) *avatarRenderer {
	return test.WidgetRenderer(a).(*avatarRenderer)
}

// showsPhoto reports whether a draws a photo rather than initials.
func showsPhoto(a *avatar) bool {
	r := avatarRendererOf(a)
	return a.photo != nil && r.photo != nil && r.photo.Visible() && r.photo.Image != nil && !r.circle.Visible()
}

// showsInitials reports whether a draws its initials and no photo.
func showsInitials(a *avatar) bool {
	r := avatarRendererOf(a)
	return a.photo == nil && r.circle.Visible() && r.text.Text != "" &&
		(r.photo == nil || !r.photo.Visible())
}

func photoHarness(t *testing.T, delay time.Duration) *harness {
	t.Helper()
	h := newHarness(t, preview.Options{
		Paired: true, Pins: config.MaxPinned, ExtraConversations: 8,
		Photos: true, PhotoDelay: delay,
	})
	h.waitReady()
	h.waitFor("the pins", func() bool { return len(h.shell.main.pinned.pins) == config.MaxPinned })
	return h
}

func TestPinsShowInitialsWhilePhotosLoad(t *testing.T) {
	h := photoHarness(t, photoDelayNever)
	header := h.shell.main.pinned
	for i, p := range header.pins {
		if !showsInitials(header.cells[i].avatar) {
			t.Fatalf("pin %s: no initials while its photo loads", p.ID)
		}
		asked := h.backend.AvatarCalls(p.ID) > 0
		if asked == p.IsGroup {
			t.Fatalf("pin %s (group %v): asked for its photo = %v; only 1:1 pins are asked", p.ID, p.IsGroup, asked)
		}
	}
}

func TestPinsShowPhotoAfterAvatarChangedAndInitialsWithout(t *testing.T) {
	h := photoHarness(t, 0)
	header := h.shell.main.pinned
	var withPhoto, without int
	for _, p := range header.pins {
		if h.backend.HasPhoto(p.ID) {
			withPhoto++
		} else {
			without++
		}
	}
	if withPhoto == 0 || without == 0 {
		t.Fatalf("fixture needs pins with and without a photo: %d with, %d without", withPhoto, without)
	}
	h.waitFor("every photo to arrive", func() bool {
		for i, p := range header.pins {
			if h.backend.HasPhoto(p.ID) && !showsPhoto(header.cells[i].avatar) {
				return false
			}
		}
		return true
	})
	for i, p := range header.pins {
		a := header.cells[i].avatar
		if !h.backend.HasPhoto(p.ID) {
			if !showsInitials(a) {
				t.Fatalf("pin %s has no photo but does not show initials", p.ID)
			}
			continue
		}
		img := avatarRendererOf(a).photo
		d := laidOutDiameter(a)
		if img.CornerRadius != d/2 {
			t.Fatalf("pin %s photo corner radius %v, want %v (round)", p.ID, img.CornerRadius, d/2)
		}
		if img.ScaleMode != canvas.ImageScaleSmooth {
			t.Fatalf("pin %s photo is not smoothly scaled", p.ID)
		}
	}
}

// laidOutDiameter is the avatar's laid-out diameter.
func laidOutDiameter(a *avatar) float32 {
	s := a.Size()
	return min(s.Width, s.Height)
}

func TestGroupsAreNeverAskedForAPhoto(t *testing.T) {
	newThemedApp(t)
	b := &spyBackend{Backend: preview.New(preview.Options{Photos: true, PhotoDelay: 0})}
	t.Cleanup(func() { _ = b.Close() })
	header := newPinnedHeader(func(domain.Conversation) {}, func(domain.Conversation, *fyne.PointEvent) {})
	header.photo = backendPhotos(b)
	group := domain.Conversation{ID: "group-1", Name: "Book Club", IsGroup: true}
	header.update([]domain.Conversation{group}, "")
	header.avatarChanged(group.ID)
	if n := b.AvatarCalls(group.ID); n != 0 {
		t.Fatalf("a group was asked for its photo %d times", n)
	}
	if !showsInitials(header.cells[0].avatar) {
		t.Fatal("a group pin must show initials")
	}
}

func TestListPhotosOffByDefault(t *testing.T) {
	if config.AvatarsInList {
		t.Skip("built with list photos on")
	}
	h := newHarness(t, preview.Options{Paired: true, Photos: true, PhotoDelay: 0})
	h.waitReady()
	l := h.shell.main.list
	if l.photos {
		t.Fatal("list photos are on although config.AvatarsInList is false")
	}
	l.list.Refresh()
	h.queue.drain()
	for _, c := range l.items {
		if n := h.backend.AvatarCalls(c.ID); n != 0 {
			t.Fatalf("list switch off, but row %s was asked for its photo %d times", c.ID, n)
		}
	}
	forEachVisibleRow(l, func(r *conversationRow) {
		if avatarRendererOf(r.avatar).photo != nil {
			t.Fatalf("list switch off, but row %s created an image", r.conv.ID)
		}
	})
}

func TestListPhotosWhenSwitchedOn(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, Photos: true, PhotoDelay: 0})
	h.waitReady()
	l := h.shell.main.list
	l.photos = true // what config.AvatarsInList = true gives
	l.list.Refresh()
	h.waitFor("visible rows to show their photos", func() bool {
		ok, seen := true, 0
		forEachVisibleRow(l, func(r *conversationRow) {
			seen++
			if h.backend.HasPhoto(r.conv.ID) != showsPhoto(r.avatar) {
				ok = false
			}
		})
		return ok && seen > 0
	})
}

func TestAvatarReusesOneImage(t *testing.T) {
	newThemedApp(t)
	a := newAvatar()
	a.set("c1", "Alex Example")
	w := test.NewTempWindow(t, a)
	w.Resize(fyne.NewSquareSize(100))
	if avatarRendererOf(a).photo != nil {
		t.Fatal("an image was created before any photo")
	}
	first := image.NewRGBA(image.Rect(0, 0, config.AvatarSide, config.AvatarSide))
	a.setPhoto(first)
	img := avatarRendererOf(a).photo
	if !showsPhoto(a) {
		t.Fatal("photo not shown")
	}
	a.setPhoto(nil)
	if !showsInitials(a) || img.Image != nil {
		t.Fatal("clearing the photo must show initials and drop the image")
	}
	a.setPhoto(image.NewRGBA(image.Rect(0, 0, config.AvatarSide, config.AvatarSide)))
	if avatarRendererOf(a).photo != img {
		t.Fatal("a second photo created a second canvas.Image")
	}
}

func TestAvatarChangedForUnknownConversationIsIgnored(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.waitReady()
	h.shell.handle(view.Change{Kind: view.AvatarChanged, ConvID: "not-here"})
	h.shell.main.list.photos = true
	h.shell.handle(view.Change{Kind: view.AvatarChanged, ConvID: "not-here"})
}

// forEachVisibleRow calls fn for the conversation rows the list has bound.
func forEachVisibleRow(l *conversationList, fn func(*conversationRow)) {
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if t, ok := holderRow[*convTemplate](o); ok {
			if t.row.root.Visible() && t.row.conv.ID != "" {
				fn(t.row)
			}
			return
		}
		if c, ok := o.(*fyne.Container); ok {
			for _, child := range c.Objects {
				walk(child)
			}
		}
		if wd, ok := o.(fyne.Widget); ok {
			for _, child := range test.WidgetRenderer(wd).Objects() {
				walk(child)
			}
		}
	}
	walk(l.list)
}

// Fyne must never decode avatar bytes (§13.3 MUST): the UI builds images
// only from decoded image.Image values, never from readers, files,
// resources or URIs.
func TestUINeverAsksFyneToDecodeImages(t *testing.T) {
	// Also the field forms: canvas.Image.File and .Resource make Fyne decode.
	forbidden := regexp.MustCompile(`NewImageFrom(Reader|File|Resource|URI)|ImageFrom(Reader|File|Resource|URI)\(|image\.Decode\(|\.(File|Resource)\s*=[^=]`)
	var files []string
	for _, pattern := range []string{"*.go", "preview/*.go", "theme/*.go", "cmd/*/*.go"} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	if len(files) == 0 {
		t.Fatal("no source files found")
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if loc := forbidden.FindIndex(src); loc != nil {
			t.Fatalf("%s: %q lets Fyne or image.Decode decode bytes", f, src[loc[0]:loc[1]])
		}
	}
}
