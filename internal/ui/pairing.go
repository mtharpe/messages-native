package ui

import (
	"context"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// pairingStage is where the pairing screen is.
type pairingStage int

const (
	stageConsent pairingStage = iota
	stageStarting
	stageShowingQR
	stagePaired
	stageFailed
)

// consentMaxWidth keeps the consent text readable on wide windows.
const consentMaxWidth = 520

// pairingView is the consent screen and, after "Connect", the QR code.
// It is the only holder of the QR bitmap, and drops it on success, cancel,
// failure and close (docs/security.md R-QR-2).
type pairingView struct {
	backend view.Backend
	run     runner

	root     *fyne.Container
	notice   *widget.Label // why the user must pair again, if any
	consent  *fyne.Container
	scan     *fyne.Container
	message  *widget.Label
	qr       *canvas.Image
	connect  *widget.Button
	cancel   *widget.Button
	tryAgain *widget.Button

	mu      sync.Mutex // guards stop: Close may come from the window callback
	stop    context.CancelFunc
	attempt int
	stage   pairingStage
}

func newPairingView(backend view.Backend, run runner) *pairingView {
	v := &pairingView{backend: backend, run: run}

	title := widget.NewLabelWithStyle(consentTitle, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	title.SizeName = "headingText"
	body := widget.NewLabel(consentBody)
	body.Wrapping = fyne.TextWrapWord
	v.connect = widget.NewButton(connectLabel, v.onConnect)
	v.connect.Importance = widget.HighImportance
	v.notice = widget.NewLabel("")
	v.notice.Wrapping = fyne.TextWrapWord
	v.notice.Importance = widget.WarningImportance
	v.notice.Hide()
	v.consent = container.NewVBox(title, v.notice, body, container.NewCenter(v.connect))

	v.qr = canvas.NewImageFromImage(nil)
	v.qr.FillMode = canvas.ImageFillContain
	v.qr.ScaleMode = canvas.ImageScalePixels
	v.qr.SetMinSize(fyne.NewSquareSize(qrDisplaySize))
	scanTitleLabel := widget.NewLabelWithStyle(scanTitle, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	steps := widget.NewLabel(scanSteps)
	steps.Wrapping = fyne.TextWrapWord
	steps.Alignment = fyne.TextAlignCenter
	v.message = widget.NewLabel("")
	v.message.Alignment = fyne.TextAlignCenter
	v.message.Wrapping = fyne.TextWrapWord
	v.cancel = widget.NewButton(cancelLabel, v.onCancel)
	v.tryAgain = widget.NewButton(tryAgainLabel, v.onConnect)
	v.tryAgain.Importance = widget.HighImportance
	v.scan = container.NewVBox(scanTitleLabel, container.NewCenter(v.qr), steps, v.message,
		container.NewCenter(container.NewHBox(v.cancel, v.tryAgain)))

	column := container.New(&maxWidthLayout{max: consentMaxWidth}, container.NewStack(v.consent, v.scan))
	v.root = container.NewVBox(layout.NewSpacer(), column, layout.NewSpacer())
	v.show(stageConsent)
	return v
}

// setNotice shows why pairing is needed again ("" hides it).
func (v *pairingView) setNotice(text string) {
	v.notice.SetText(text)
	v.notice.Hidden = text == ""
	v.consent.Refresh()
}

// object is the view's root.
func (v *pairingView) object() fyne.CanvasObject { return v.root }

// onConnect is the consent click: only now may the network be used (R-CO-1).
func (v *pairingView) onConnect() {
	ctx, cancel := context.WithCancel(context.Background())
	v.mu.Lock()
	if v.stop != nil {
		v.stop()
	}
	v.stop = cancel
	v.attempt++
	attempt := v.attempt
	v.mu.Unlock()
	v.show(stageStarting)

	go func() {
		updates, err := v.backend.StartPairing(ctx)
		if err != nil {
			v.run(func() { v.finish(attempt, stageFailed) })
			return
		}
		for u := range updates {
			v.run(func() { v.apply(attempt, u) })
		}
	}()
}

// apply handles one pairing update on the UI goroutine. Updates from an
// older attempt (after Cancel or Try again) are ignored.
func (v *pairingView) apply(attempt int, u domain.PairingUpdate) {
	if !v.isCurrent(attempt) {
		return
	}
	switch u.Step {
	case domain.PairingQR:
		img, err := renderQR(u.QR)
		if err != nil {
			v.finish(attempt, stageFailed)
			return
		}
		v.qr.Image = img
		v.qr.Refresh()
		v.show(stageShowingQR)
	case domain.PairingSucceeded:
		v.finish(attempt, stagePaired)
	case domain.PairingFailed:
		v.finish(attempt, stageFailed)
	}
}

func (v *pairingView) isCurrent(attempt int) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return attempt == v.attempt && v.stop != nil
}

// finish ends the attempt: the QR is dropped in every outcome.
func (v *pairingView) finish(attempt int, stage pairingStage) {
	if !v.isCurrent(attempt) {
		return
	}
	v.dropQR()
	v.mu.Lock()
	v.stop() // releases the context; pairing has ended anyway
	v.stop = nil
	v.mu.Unlock()
	v.show(stage)
}

func (v *pairingView) onCancel() {
	v.Close()
	v.show(stageConsent)
}

// Close stops pairing and drops the QR. Safe to call more than once.
func (v *pairingView) Close() {
	v.mu.Lock()
	if v.stop != nil {
		v.stop()
		v.stop = nil
	}
	v.attempt++
	v.mu.Unlock()
	v.dropQR()
}

func (v *pairingView) dropQR() {
	v.qr.Image = nil
	v.qr.Refresh()
}

// show switches the visible parts for a stage.
func (v *pairingView) show(stage pairingStage) {
	v.stage = stage
	if stage == stageConsent {
		v.scan.Hide()
		v.consent.Show()
		return
	}
	v.consent.Hide()
	v.scan.Show()
	v.qr.Hidden = stage != stageShowingQR
	v.cancel.Hidden = stage == stagePaired || stage == stageFailed
	v.tryAgain.Hidden = stage != stageFailed
	switch stage {
	case stageStarting:
		v.message.SetText(startingText)
	case stageShowingQR:
		v.message.SetText("")
	case stagePaired:
		v.message.SetText(pairedText)
	case stageFailed:
		v.message.SetText(pairFailedText)
	}
	v.scan.Refresh()
}
