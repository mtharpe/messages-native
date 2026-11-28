package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// measureCacheLimit bounds the bubble-size cache (entries, not bytes); the
// window holds at most 200 messages, so this covers a few widths.
const measureCacheLimit = 1024

type measureKey struct {
	text  string
	width float32
}

// bubbleMeasurer sizes bubble text with a real Label off-screen, so the row
// height given to the list matches what the bubble draws exactly.
type bubbleMeasurer struct {
	natural *widget.Label // no wrapping: one line per paragraph
	wrapped *widget.Label
	cache   map[measureKey]fyne.Size
}

func newBubbleMeasurer() *bubbleMeasurer {
	wrapped := widget.NewLabel("")
	wrapped.Wrapping = fyne.TextWrapWord
	return &bubbleMeasurer{natural: widget.NewLabel(""), wrapped: wrapped, cache: map[measureKey]fyne.Size{}}
}

// size returns the label size of text in a bubble at most maxWidth wide.
func (m *bubbleMeasurer) size(text string, maxWidth float32) fyne.Size {
	key := measureKey{text: text, width: maxWidth}
	if s, ok := m.cache[key]; ok {
		return s
	}
	m.natural.SetText(text)
	width := min(m.natural.MinSize().Width, maxWidth)
	m.wrapped.SetText(text)
	m.wrapped.Resize(fyne.NewSize(width, 0))
	s := fyne.NewSize(width, m.wrapped.MinSize().Height)
	if len(m.cache) >= measureCacheLimit {
		clear(m.cache)
	}
	m.cache[key] = s
	return s
}
