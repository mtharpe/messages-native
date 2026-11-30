package ui

import "fyne.io/fyne/v2"

// startIdleFlush repaints w once the UI has been quiet past Fyne's cache
// lifetime, so Fyne frees what the session no longer shows (idle_flush.go).
// After each repaint it asks the backend for a memory release when the
// backend offers one, so the memory the repaint frees goes back to the
// system. That is the Controller's Touch (internal/app/idle.go): Touch marks
// activity and re-arms the Controller's one-shot idle release, which then
// runs about IdleReleaseAfter later, after the repainted frame. Do not swap
// it for a direct release (it would run before the frame) and do not make
// Touch a no-op. Scrolling and typing are deliberately not forwarded to
// Touch: the Controller releases once per idle period after its own events.
func (s *shell) startIdleFlush(w fyne.Window) {
	var release func()
	if t, ok := s.backend.(interface{ Touch() }); ok {
		release = t.Touch
	}
	s.idle = newIdleFlusher(s.run, s.now, realAfterFunc, func() { repaintWindow(w) }, release)
	s.idle.note()
}

// noteActivity records scrolling or typing (the panes' activitySink).
func (s *shell) noteActivity() { s.idle.note() }

// repaintWindow marks the whole content dirty, so the next frame repaints
// and runs Fyne's cache cleanup. It changes nothing on screen: Fyne drops
// the textures of the content tree and uploads again only what is visible.
func repaintWindow(w fyne.Window) {
	if content := w.Content(); content != nil {
		w.Canvas().Refresh(content)
	}
}
