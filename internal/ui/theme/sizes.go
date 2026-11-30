package theme

import (
	"fyne.io/fyne/v2"
	fynetheme "fyne.io/fyne/v2/theme"
)

// Rounded, roomy sizes (Fyne device-independent pixels).
var sizes = map[fyne.ThemeSizeName]float32{
	fynetheme.SizeNameInputRadius:     20,
	fynetheme.SizeNameButtonRadius:    18,
	fynetheme.SizeNameSelectionRadius: 12,
	fynetheme.SizeNameInputBorder:     0,
	fynetheme.SizeNameScrollBarRadius: 4,
	fynetheme.SizeNameCardRadius:      16,
	fynetheme.SizeNameDialogRadius:    24,
	fynetheme.SizeNamePopupRadius:     12,
	fynetheme.SizeNameMenuRadius:      12,
	fynetheme.SizeNameText:            14,
	fynetheme.SizeNameHeadingText:     22,
	fynetheme.SizeNameSubHeadingText:  16,
	fynetheme.SizeNameCaptionText:     11,

	SizeNameBubbleRadius:  18,
	SizeNameAvatar:        40,
	SizeNameBubblePadding: 10,
	SizeNamePinnedAvatar:  60,
	SizeNameUnreadDot:     14,

	SizeNameUnreadDotRadius: 7,
}
