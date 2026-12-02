package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	mntheme "messages-native/internal/ui/theme"
)

// statusBar is the strip under the content: connection state and the explicit
// action to take the session on this machine.
type statusBar struct {
	backend  view.Backend
	root     *fyne.Container
	icon     *widget.Icon
	label    *widget.Label
	useHere  *widget.Button
	retry    *widget.Button
	activity *widget.Activity
}

func newStatusBar(backend view.Backend) *statusBar {
	b := &statusBar{backend: backend}
	b.icon = widget.NewIcon(fynetheme.InfoIcon())
	b.label = widget.NewLabel("")
	b.label.Truncation = fyne.TextTruncateEllipsis
	b.useHere = widget.NewButton(useHereLabel, backend.UseHere)
	b.useHere.Importance = widget.HighImportance
	b.retry = widget.NewButton(tryAgainStatus, backend.Reconnect)
	b.retry.Importance = widget.HighImportance
	b.activity = widget.NewActivity()
	b.activity.Hide()
	b.root = container.NewBorder(nil, nil, b.icon, container.NewHBox(b.activity, b.useHere, b.retry), b.label)
	return b
}

func (b *statusBar) object() fyne.CanvasObject { return b.root }

// update shows the text and icon for a status.
func (b *statusBar) update(s view.Status) {
	text, icon := statusText(s)
	b.label.SetText(text)
	b.icon.SetResource(icon)
	b.useHere.Hidden = s.State != domain.StateActiveElsewhere
	b.retry.Hidden = s.State != domain.StateError
	if s.State == domain.StateTakingOver {
		b.activity.Show()
		b.activity.Start()
	} else {
		b.activity.Stop()
		b.activity.Hide()
	}
	b.root.Refresh()
}

// statusText maps a status to its line. Error details are never shown: they
// can quote protocol data (docs/security.md R-LG-2).
func statusText(s view.Status) (string, fyne.Resource) {
	if s.Cause == domain.CauseNetwork && s.State != domain.StateReady && s.State != domain.StateUnpaired {
		return statusOffline, fynetheme.WarningIcon()
	}
	switch s.State {
	case domain.StateReady:
		return statusConnected, fynetheme.ConfirmIcon()
	case domain.StateConnecting:
		return statusConnecting, fynetheme.ViewRefreshIcon()
	case domain.StateReconnecting:
		return statusReconnecting, fynetheme.ViewRefreshIcon()
	case domain.StatePhoneOffline:
		return statusPhoneOffline, fynetheme.WarningIcon()
	case domain.StateActiveElsewhere:
		return view.PausedText, fynetheme.InfoIcon()
	case domain.StateTakingOver:
		return statusTakingOver, fynetheme.ViewRefreshIcon()
	case domain.StateError:
		return statusError, fynetheme.ErrorIcon()
	case domain.StatePairing:
		return statusPairing, fynetheme.InfoIcon()
	default:
		return statusUnpaired, fynetheme.InfoIcon()
	}
}

// bannerStack shows the persistent warnings above the content.
type bannerStack struct {
	root *fyne.Container
}

func newBannerStack() *bannerStack {
	return &bannerStack{root: container.NewVBox()}
}

func (b *bannerStack) object() fyne.CanvasObject { return b.root }

func (b *bannerStack) update(s view.Status) {
	b.root.RemoveAll()
	for _, banner := range s.Banners {
		b.root.Add(newBanner(bannerText(banner)))
	}
	if s.PreservedCache {
		b.root.Add(newBanner(bannerPreservedCache))
	}
	if s.State == domain.StateActiveElsewhere {
		b.root.Add(newBanner(view.PausedText))
		if s.Cause == domain.CauseTakeOverFailed {
			b.root.Add(newBanner(view.TakeOverFailedText))
		}
	}
	b.root.Refresh()
}

func bannerText(b view.Banner) string {
	switch b {
	case view.BannerSessionNotSaved:
		return bannerSessionNotSaved
	case view.BannerSessionSaveFailed:
		return bannerSessionSaveFailed
	case view.BannerCacheMemoryOnly:
		return bannerCacheMemoryOnly
	case view.BannerUnpairFailed:
		return view.GaiaUnpairFailedText
	case view.BannerCacheKeyDeleteFailed:
		return bannerCacheKeyFailed
	case view.BannerSessionDeleteFailed:
		return bannerSessionDeleteFailed
	case view.BannerLoggedOut:
		return view.GaiaLoggedOutText
	case view.BannerForeignSession:
		return view.ForeignSessionText
	default:
		return ""
	}
}

func newBanner(text string) fyne.CanvasObject {
	bg := newThemedRect(mntheme.ColorNameBanner, "")
	label := widget.NewLabel(text)
	label.Wrapping = fyne.TextWrapWord
	icon := widget.NewIcon(fynetheme.WarningIcon())
	return container.NewStack(bg, container.NewBorder(nil, nil, icon, nil, label))
}
