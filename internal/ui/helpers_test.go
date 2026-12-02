package ui

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
	mntheme "messages-native/internal/ui/theme"
)

// waitTimeout bounds every wait; nothing in these tests sleeps.
const waitTimeout = 15 * time.Second

// recheckEvery re-evaluates a wait condition even when no UI work arrives,
// for conditions on backend state that sends no UI notification (a session
// saved in the keychain, for instance).
const recheckEvery = 10 * time.Millisecond

// testWindowSize is the size UI tests render at.
var testWindowSize = fyne.NewSize(960, 640)

// fixedNow is the clock of every UI test.
var fixedNow = time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)

// uiQueue stands in for fyne.Do: callbacks queue up and the test goroutine
// runs them, so widgets are only ever touched by one goroutine.
type uiQueue struct {
	mu     sync.Mutex
	fns    []func()
	signal chan struct{}
}

func newUIQueue() *uiQueue { return &uiQueue{signal: make(chan struct{}, 1)} }

func (q *uiQueue) run(fn func()) {
	q.mu.Lock()
	q.fns = append(q.fns, fn)
	q.mu.Unlock()
	select {
	case q.signal <- struct{}{}:
	default:
	}
}

func (q *uiQueue) drain() {
	for {
		q.mu.Lock()
		fns := q.fns
		q.fns = nil
		q.mu.Unlock()
		if len(fns) == 0 {
			return
		}
		for _, fn := range fns {
			fn()
		}
	}
}

// waitFor runs queued UI work until cond holds. It wakes on new UI work, and
// also every recheckEvery for conditions that no UI work announces.
func (q *uiQueue) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	timer := time.NewTimer(waitTimeout)
	defer timer.Stop()
	tick := time.NewTicker(recheckEvery)
	defer tick.Stop()
	for {
		q.drain()
		if cond() {
			return
		}
		select {
		case <-q.signal:
		case <-tick.C:
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// spyBackend counts pairing calls, to prove consent comes first and that the
// QR path is never used (ADR §14.6).
type spyBackend struct {
	*preview.Backend
	pairingCalls atomic.Int32 // Google-account attempts: StartGaiaPairing and RetryGaiaPairing
	qrCalls      atomic.Int32 // StartPairing (QR): must stay 0
	cancels      atomic.Int32 // CancelGaiaPairing
	lastCtx      atomic.Pointer[context.Context]
	beforeSend   func() // test seam: change state between the UI check and Send
}

func (s *spyBackend) Send(convID, text string) bool {
	if s.beforeSend != nil {
		s.beforeSend()
	}
	return s.Backend.Send(convID, text)
}

func (s *spyBackend) StartPairing(ctx context.Context) (<-chan domain.PairingUpdate, error) {
	s.qrCalls.Add(1)
	return s.Backend.StartPairing(ctx)
}

func (s *spyBackend) StartGaiaPairing(ctx context.Context, paste []byte) (view.GaiaPaste, <-chan view.GaiaUpdate, error) {
	s.pairingCalls.Add(1)
	s.lastCtx.Store(&ctx)
	return s.Backend.StartGaiaPairing(ctx, paste)
}

func (s *spyBackend) RetryGaiaPairing(ctx context.Context) (<-chan view.GaiaUpdate, error) {
	s.pairingCalls.Add(1)
	s.lastCtx.Store(&ctx)
	return s.Backend.RetryGaiaPairing(ctx)
}

func (s *spyBackend) CancelGaiaPairing() {
	s.cancels.Add(1)
	s.Backend.CancelGaiaPairing()
}

// pairByPaste goes through consent and pastes the sample cookies the way a
// user does (clipboard, then the paste shortcut), then clicks Connect.
func pairByPaste(t *testing.T, pv *pairingView) {
	t.Helper()
	pasteInto(t, pv, preview.SampleCookiePaste)
	test.Tap(pv.connect)
}

// pasteInto accepts consent and pastes text into the masked field.
func pasteInto(t *testing.T, pv *pairingView, text string) {
	t.Helper()
	if pv.stage == stageConsent {
		test.Tap(pv.accept)
	}
	if pv.stage != stagePaste {
		t.Fatalf("stage %v, want the paste screen", pv.stage)
	}
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent(text)
	pv.entry.TypedShortcut(&fyne.ShortcutPaste{Clipboard: clip})
}

// sharedApp is the one Fyne test app of this package. A new app per test
// made Fyne clear and re-parse its fonts every time, while renderers from
// earlier tests kept the old fonts alive: about 15 MB per test, 1.2 GB peak
// under -race for the package, enough for the OOM killer on a busy machine.
var sharedApp fyne.App

// UI tests must not use t.Parallel: they share this one Fyne app (its
// Settings and fyne.CurrentApp), which would then race.
func TestMain(m *testing.M) {
	sharedApp = test.NewApp()
	sharedApp.Settings().SetTheme(mntheme.New())
	os.Exit(m.Run())
}

// newThemedApp returns the shared test app with the Messages Native theme
// (restored if a test such as the screenshots switched the variant).
func newThemedApp(t *testing.T) fyne.App {
	t.Helper()
	if _, ok := sharedApp.Settings().Theme().(mntheme.Theme); !ok {
		sharedApp.Settings().SetTheme(mntheme.New())
	}
	fyne.SetCurrentApp(sharedApp)
	return sharedApp
}

type harness struct {
	t       *testing.T
	queue   *uiQueue
	backend *spyBackend
	shell   *shell
	window  fyne.Window
}

func newHarness(t *testing.T, opts preview.Options) *harness {
	t.Helper()
	newThemedApp(t)
	opts.Now = func() time.Time { return fixedNow }
	b := &spyBackend{Backend: preview.New(opts)}
	t.Cleanup(func() { _ = b.Close() })
	q := newUIQueue()
	s := newShell(b, q.run, opts.Now)
	w := test.NewTempWindow(t, nil)
	s.attach(w)
	w.Resize(testWindowSize)
	t.Cleanup(s.close)
	return &harness{t: t, queue: q, backend: b, shell: s, window: w}
}

func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	h.queue.waitFor(h.t, what, cond)
}

// waitReady waits for a paired preview to list its conversations.
func (h *harness) waitReady() {
	h.t.Helper()
	h.waitFor("the list", func() bool {
		return h.shell.main != nil && len(h.shell.main.list.items) > 0 &&
			h.backend.Status().State == domain.StateReady
	})
}

// openFirst selects the first conversation and waits for its messages.
func (h *harness) openFirst() *threadView {
	h.t.Helper()
	h.waitReady()
	h.shell.main.list.list.Select(0)
	tv := h.shell.main.thread
	h.waitFor("thread messages", func() bool { return firstMessageIndex(tv.items) >= 0 })
	return tv
}

// visibleTexts collects every string drawn in the window.
func visibleTexts(w fyne.Window) []string {
	var out []string
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *canvas.Text:
			out = append(out, v.Text)
		case *widget.Label:
			out = append(out, v.Text)
		case *widget.Entry:
			out = append(out, v.Text)
		case *pasteEntry:
			out = append(out, v.Text)
		case *widget.RichText:
			out = append(out, v.String())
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
	walk(w.Canvas().Content())
	return out
}

// renderedRows returns the message rows present in the rendered window:
// only those exist as widgets, whatever the thread length.
func renderedRows(w fyne.Window) []*messageRow {
	var out []*messageRow
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if row, ok := holderRow[*messageRow](o); ok {
			if o.Visible() {
				out = append(out, row)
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
	walk(w.Canvas().Content())
	return out
}

// renderedRowFor returns the on-screen row showing the item with that key.
func renderedRowFor(w fyne.Window, it threadItem) *messageRow {
	for _, r := range renderedRows(w) {
		if r.item.kind == it.kind && r.item.key() == it.key() {
			return r
		}
	}
	return nil
}

// cacheRenderer returns a widget's renderer (as the driver would).
func cacheRenderer(w fyne.Widget) fyne.WidgetRenderer { return test.WidgetRenderer(w) }
