package ui

import (
	"fyne.io/fyne/v2"
	fynetheme "fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	mntheme "messages-native/internal/ui/theme"
)

// plainText is a one-segment RichText: TextSegment only, never Markdown
// (docs/security.md R-IN-1). It allows a theme colour and caption size,
// which widget.Label does not.
type plainText struct {
	*widget.RichText
	seg *widget.TextSegment
}

func newPlainText(colorName fyne.ThemeColorName, sizeName fyne.ThemeSizeName) *plainText {
	seg := &widget.TextSegment{Style: widget.RichTextStyle{
		ColorName: colorName,
		SizeName:  sizeName,
		Inline:    true,
	}}
	return &plainText{RichText: widget.NewRichText(seg), seg: seg}
}

// truncating makes the text end in an ellipsis when too long; its minimum
// width then collapses, so use it only where the layout gives the width.
func (p *plainText) truncating() *plainText {
	p.Truncation = fyne.TextTruncateEllipsis
	return p
}

// newMetaText is the grey caption used for times, snippets and statuses.
func newMetaText() *plainText {
	return newPlainText(mntheme.ColorNameMetaText, fynetheme.SizeNameCaptionText)
}

// set changes the text, colour and weight, refreshing only on change.
func (p *plainText) set(text string, colorName fyne.ThemeColorName, bold bool) {
	if p.seg.Text == text && p.seg.Style.ColorName == colorName && p.seg.Style.TextStyle.Bold == bold {
		return
	}
	p.seg.Text = text
	p.seg.Style.ColorName = colorName
	p.seg.Style.TextStyle.Bold = bold
	p.Refresh()
}
