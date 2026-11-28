package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/widget"

	"messages-native/internal/config"
)

// Run opens the main window and blocks until it is closed.
func Run() {
	fyneApp := app.NewWithID(config.AppID)
	window := fyneApp.NewWindow(config.WindowTitle)
	window.Resize(fyne.NewSize(config.WindowWidth, config.WindowHeight))
	window.SetContent(widget.NewLabel("Messages Native"))
	window.ShowAndRun()
}
