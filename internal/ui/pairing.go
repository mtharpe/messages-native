package ui

import (
	"context"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// pairingStage is where the pairing screen is (ADR §14.6):
// Consent → Paste → Connecting → Emoji → Paired | Failed (retry).
type pairingStage int

const (
	stageConsent pairingStage = iota
	stagePaste
	stageConnecting
	stageEmoji
	stagePaired
	stageFailed
)

// consentMaxWidth keeps the pairing texts readable on wide windows.
const consentMaxWidth = 560

// pairingView is the Google-account pairing screen. It holds the paste only
// between the user's paste and the Connect click, and the emoji only while
// it is shown; both are dropped on every way out (R-GA-3, R-GA-9).
type pairingView struct {
	backend view.Backend
	run     runner
	now     func() time.Time

	root    *fyne.Container
	notice  *widget.Label // why the user must pair again, if any
	consent *fyne.Container
	paste   *fyne.Container
	attempt *fyne.Container // connecting, emoji, paired, failed

	accept      *widget.Button
	entry       *pasteEntry
	pasteResult *widget.Label // "N of 7 cookies found", or why the paste failed
	connect     *widget.Button

	stepTitle *widget.Label
	emoji     *emojiPicture
	countdown *widget.Label
	message   *widget.Label
	cancel    *widget.Button
	tryAgain  *widget.Button
	repaste   *widget.Button

	mu      sync.Mutex // guards stop and gen: Close may come from the window callback
	stop    context.CancelFunc
	gen     int // bumped by every attempt and every way out; stale updates are ignored
	stage   pairingStage
	ticker  *countdownTicker
	expires time.Time
}

func newPairingView(backend view.Backend, run runner, now func() time.Time) *pairingView {
	v := &pairingView{backend: backend, run: run, now: now}
	v.buildConsent()
	v.buildPaste()
	v.buildAttempt()
	column := container.New(&maxWidthLayout{max: consentMaxWidth},
		container.NewStack(v.consent, v.paste, v.attempt))
	v.root = container.NewStack(container.NewVScroll(
		container.NewVBox(layout.NewSpacer(), column, layout.NewSpacer())))
	v.show(stageConsent)
	return v
}

func (v *pairingView) buildConsent() {
	v.notice = wrappedLabel("")
	v.notice.Importance = widget.WarningImportance
	v.notice.Hide()
	v.accept = widget.NewButton(consentContinueLabel, func() { v.show(stagePaste) })
	v.accept.Importance = widget.HighImportance
	v.consent = container.NewVBox(heading(consentTitle), v.notice,
		wrappedLabel(view.GaiaConsentText), container.NewCenter(v.accept))
}

func (v *pairingView) buildPaste() {
	v.entry = newPasteEntry()
	v.connect = widget.NewButton(connectLabel, v.onConnect)
	v.connect.Importance = widget.HighImportance
	v.entry.OnChanged = func(text string) { v.setConnectEnabled(text != "") }
	v.entry.OnSubmitted = func(string) { v.onConnect() }
	v.pasteResult = wrappedLabel("")
	v.pasteResult.Importance = widget.WarningImportance
	v.pasteResult.Hide()
	note := wrappedLabel(clipboardNote)
	note.Importance = widget.LowImportance
	only := wrappedLabel(pasteOnlyHere)
	only.Importance = widget.LowImportance
	back := widget.NewButton(backLabel, func() { v.leaveToConsent() })
	v.paste = container.NewVBox(heading(pasteTitle), wrappedLabel(pasteSteps), v.entry,
		v.pasteResult, note, only, container.NewCenter(container.NewHBox(back, v.connect)))
}

func (v *pairingView) buildAttempt() {
	v.stepTitle = heading("")
	v.emoji = newEmojiPicture()
	v.countdown = widget.NewLabel("")
	v.countdown.Alignment = fyne.TextAlignCenter
	v.message = wrappedLabel("")
	v.message.Alignment = fyne.TextAlignCenter
	v.cancel = widget.NewButton(cancelLabel, v.onCancel)
	v.tryAgain = widget.NewButton(tryAgainLabel, v.onTryAgain)
	v.tryAgain.Importance = widget.HighImportance
	v.repaste = widget.NewButton(pasteAgainText, v.onPasteAgain)
	v.attempt = container.NewVBox(v.stepTitle, v.emoji.object(), v.countdown, v.message,
		container.NewCenter(container.NewHBox(v.cancel, v.tryAgain, v.repaste)))
}

// setNotice shows why pairing is needed again ("" hides it).
func (v *pairingView) setNotice(text string) {
	v.notice.SetText(text)
	v.notice.Hidden = text == ""
	v.consent.Refresh()
}

// object is the view's root.
func (v *pairingView) object() fyne.CanvasObject { return v.root }

// setPasteResult shows the outcome of reading a paste ("" hides it).
func (v *pairingView) setPasteResult(text string) {
	v.pasteResult.SetText(text)
	v.pasteResult.Hidden = text == ""
}

func (v *pairingView) setConnectEnabled(on bool) {
	if on {
		v.connect.Enable()
	} else {
		v.connect.Disable()
	}
}

// onConnect is the only path to the network (R-CO-1): the paste goes to the
// backend, which zeroes it; the field, its undo history and the system
// clipboard are emptied first (R-GA-3).
func (v *pairingView) onConnect() {
	if v.stage != stagePaste || v.entry.Text == "" {
		return
	}
	paste := v.entry.take()
	clearClipboard()
	ctx, gen := v.begin()
	v.setPasteResult("")
	v.show(stageConnecting)
	go func() {
		info, updates, err := v.backend.StartGaiaPairing(ctx, paste)
		v.run(func() { v.started(gen, info, updates, err) })
	}()
}

// started handles StartGaiaPairing's answer: a paste problem goes back to the
// paste screen with its reason, otherwise the attempt's updates follow.
func (v *pairingView) started(gen int, info view.GaiaPaste, updates <-chan view.GaiaUpdate, err error) {
	if !v.isCurrent(gen) {
		return
	}
	if err != nil {
		v.end(gen)
		text := pasteErrorText(err)
		if info.Total > 0 {
			text = cookiesFoundText(info.Found, info.Total, info.Missing)
		}
		v.setPasteResult(text)
		v.show(stagePaste)
		return
	}
	v.follow(gen, updates)
}

func (v *pairingView) onTryAgain() {
	ctx, gen := v.begin()
	v.show(stageConnecting)
	go func() {
		updates, err := v.backend.RetryGaiaPairing(ctx)
		v.run(func() {
			if err != nil {
				v.end(gen)
				v.fail(view.GaiaUpdate{Step: domain.PairingFailed, Err: err})
				return
			}
			v.follow(gen, updates)
		})
	}()
}

// follow applies an attempt's updates on the UI goroutine.
func (v *pairingView) follow(gen int, updates <-chan view.GaiaUpdate) {
	go func() {
		for u := range updates {
			v.run(func() { v.apply(gen, u) })
		}
	}()
}

// apply handles one update. Updates of an older attempt (after Cancel, Try
// again or close) are ignored.
func (v *pairingView) apply(gen int, u view.GaiaUpdate) {
	if !v.isCurrent(gen) {
		return
	}
	switch u.Step {
	case domain.PairingEmoji:
		if !validPairingEmoji(u.Emoji) {
			v.end(gen)
			v.backend.CancelGaiaPairing()
			v.fail(view.GaiaUpdate{Step: domain.PairingFailed, Err: errBadEmoji})
			return
		}
		v.emoji.set(u.Emoji)
		v.expires = u.Deadline
		v.show(stageEmoji)
	case domain.PairingSucceeded:
		v.end(gen)
		v.show(stagePaired)
	case domain.PairingFailed:
		v.end(gen)
		v.fail(u)
	}
}

// fail shows a failed attempt: its reason, and "Try again" while the held
// sign-in allows it, else "Paste again".
func (v *pairingView) fail(u view.GaiaUpdate) {
	if userCancelled(u.Err) {
		v.show(stagePaste)
		return
	}
	text := failureText(u.Err)
	if !noAttemptsLine(u.Err) {
		text += "\n" + attemptsText(u.AttemptsLeft)
	}
	v.message.SetText(text)
	v.tryAgain.Hidden = u.AttemptsLeft <= 0
	v.repaste.Hidden = false
	if u.AttemptsLeft <= 0 {
		v.repaste.Importance = widget.HighImportance
	} else {
		v.repaste.Importance = widget.MediumImportance
	}
	v.show(stageFailed)
}

// begin starts a new attempt generation with its own context.
func (v *pairingView) begin() (context.Context, int) {
	ctx, cancel := context.WithCancel(context.Background())
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stop != nil {
		v.stop()
	}
	v.stop = cancel
	v.gen++
	return ctx, v.gen
}

func (v *pairingView) isCurrent(gen int) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return gen == v.gen && v.stop != nil
}

// end releases the attempt's context once the attempt is over.
func (v *pairingView) end(gen int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if gen == v.gen && v.stop != nil {
		v.stop()
		v.stop = nil
	}
}

// abandon cancels any attempt and makes its updates stale.
func (v *pairingView) abandon() {
	v.mu.Lock()
	if v.stop != nil {
		v.stop()
		v.stop = nil
	}
	v.gen++
	v.mu.Unlock()
}

// onCancel stops the attempt; the backend drops the cookies, so the user
// pastes again.
func (v *pairingView) onCancel() {
	v.abandon()
	v.backend.CancelGaiaPairing()
	v.show(stagePaste)
}

// onPasteAgain leaves a failed attempt for a new paste; any sign-in still
// held for "Try again" is dropped.
func (v *pairingView) onPasteAgain() {
	v.abandon()
	v.backend.CancelGaiaPairing()
	v.show(stagePaste)
}

// leaveToConsent is Back on the paste screen: the paste is wiped.
func (v *pairingView) leaveToConsent() {
	v.wipePaste()
	v.setPasteResult("")
	v.show(stageConsent)
}

// wipePaste empties the field and, if it held a paste, the clipboard it came
// from (R-GA-3): leaving without Connect must not leave the cookies there. An
// empty field leaves an unrelated clipboard alone.
func (v *pairingView) wipePaste() {
	if v.entry.Text != "" {
		clearClipboard()
	}
	v.entry.wipe()
}

// Close stops pairing and drops the paste, the held cookies and the emoji.
// Safe to call more than once.
func (v *pairingView) Close() {
	v.abandon()
	v.backend.CancelGaiaPairing()
	v.wipePaste()
	v.stopCountdown()
	v.emoji.clear()
}

// show switches the visible panel for a stage.
func (v *pairingView) show(stage pairingStage) {
	v.stage = stage
	if stage != stageEmoji {
		v.stopCountdown()
		v.emoji.clear()
	}
	v.consent.Hidden = stage != stageConsent
	v.paste.Hidden = stage != stagePaste
	v.attempt.Hidden = stage < stageConnecting
	if stage == stagePaste {
		v.setConnectEnabled(v.entry.Text != "")
	}
	if stage >= stageConnecting {
		v.showAttempt(stage)
	}
	v.root.Refresh()
}

func (v *pairingView) showAttempt(stage pairingStage) {
	v.cancel.Hidden = stage != stageConnecting && stage != stageEmoji
	if stage != stageFailed {
		v.tryAgain.Hidden, v.repaste.Hidden = true, true
	}
	v.countdown.Hidden = stage != stageEmoji
	switch stage {
	case stageConnecting:
		v.stepTitle.SetText(connectingTitle)
		v.message.SetText("")
	case stageEmoji:
		v.stepTitle.SetText(emojiTitle)
		v.message.SetText("")
		v.startCountdown()
	case stagePaired:
		v.stepTitle.SetText("")
		v.message.SetText(pairedText)
	case stageFailed:
		v.stepTitle.SetText(failedTitle)
	}
}

func heading(text string) *widget.Label {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	l.SizeName = "headingText"
	l.Wrapping = fyne.TextWrapWord
	return l
}

func wrappedLabel(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	return l
}

// clearClipboard empties the system clipboard after the paste was taken
// (R-GA-3). Clipboard managers keep their own history: the paste screen says so.
func clearClipboard() {
	if app := fyne.CurrentApp(); app != nil {
		app.Clipboard().SetContent("")
	}
}
