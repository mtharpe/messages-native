package config

// AppID is the reverse-DNS application identifier, used by Fyne and as the
// keychain service name (docs/architecture.md §8).
const AppID = "dev.messagesnative.app"

// WindowTitle is the title of the main window.
const WindowTitle = "Messages"

// Initial main window size, in Fyne device-independent pixels.
const (
	WindowWidth  = 960
	WindowHeight = 640
)
