package ui

import "fyne.io/fyne/v2"

// WithBenchmarkFirstRow observes the first rendered list row once. Only the
// synthetic membench binary uses it to record geometry; the release app does
// not install a callback or log any conversation data.
func WithBenchmarkFirstRow(observe func(fyne.CanvasObject)) Option {
	return func(o *runOptions) { o.firstBenchmarkRow = observe }
}
