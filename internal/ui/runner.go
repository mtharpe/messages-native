package ui

import "fyne.io/fyne/v2"

// runner schedules fn on the Fyne goroutine. The app uses fyne.Do; tests use
// a queue they pump, because the Fyne test driver runs fyne.Do inline on the
// calling goroutine, which would race.
type runner func(fn func())

// fyneRunner is the production runner.
func fyneRunner(fn func()) { fyne.Do(fn) }
