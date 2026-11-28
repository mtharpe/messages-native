package theme

import (
	"image/color"

	"fyne.io/fyne/v2"
	fynetheme "fyne.io/fyne/v2/theme"
)

// palette is one variant (light or dark). Values are a generic Material 3
// style baseline, not copied from any product's assets.
type palette map[fyne.ThemeColorName]color.Color

func rgb(r, g, b uint8) color.NRGBA { return color.NRGBA{R: r, G: g, B: b, A: 0xff} }

func rgba(r, g, b, a uint8) color.NRGBA { return color.NRGBA{R: r, G: g, B: b, A: a} }

var lightPalette = palette{
	fynetheme.ColorNameBackground:          rgb(0xff, 0xff, 0xff),
	fynetheme.ColorNameForeground:          rgb(0x1f, 0x1f, 0x1f),
	fynetheme.ColorNamePrimary:             rgb(0x0b, 0x57, 0xd0),
	fynetheme.ColorNameForegroundOnPrimary: rgb(0xff, 0xff, 0xff),
	fynetheme.ColorNameButton:              rgb(0xe9, 0xee, 0xf6),
	fynetheme.ColorNameDisabledButton:      rgb(0xec, 0xec, 0xec),
	fynetheme.ColorNameDisabled:            rgb(0x9a, 0x9a, 0x9a),
	fynetheme.ColorNameInputBackground:     rgb(0xf0, 0xf4, 0xf9),
	fynetheme.ColorNameInputBorder:         rgba(0x00, 0x00, 0x00, 0x00),
	fynetheme.ColorNamePlaceHolder:         rgb(0x6b, 0x6f, 0x76),
	fynetheme.ColorNameHover:               rgba(0x0b, 0x57, 0xd0, 0x14),
	fynetheme.ColorNamePressed:             rgba(0x0b, 0x57, 0xd0, 0x29),
	fynetheme.ColorNameFocus:               rgba(0x0b, 0x57, 0xd0, 0x40),
	fynetheme.ColorNameSelection:           rgb(0xd3, 0xe3, 0xfd),
	fynetheme.ColorNameSeparator:           rgb(0xe3, 0xe3, 0xe3),
	fynetheme.ColorNameScrollBar:           rgba(0x00, 0x00, 0x00, 0x40),
	fynetheme.ColorNameShadow:              rgba(0x00, 0x00, 0x00, 0x22),
	fynetheme.ColorNameHeaderBackground:    rgb(0xf8, 0xfa, 0xfd),
	fynetheme.ColorNameMenuBackground:      rgb(0xf8, 0xfa, 0xfd),
	fynetheme.ColorNameOverlayBackground:   rgb(0xff, 0xff, 0xff),
	fynetheme.ColorNameError:               rgb(0xb3, 0x26, 0x1e),
	fynetheme.ColorNameWarning:             rgb(0xb0, 0x60, 0x00),
	fynetheme.ColorNameSuccess:             rgb(0x14, 0x6c, 0x2e),

	ColorNameBubbleIncoming: rgb(0xe9, 0xee, 0xf6),
	ColorNameBubbleOutgoing: rgb(0xd3, 0xe3, 0xfd),
	ColorNameBubbleFailed:   rgb(0xb3, 0x26, 0x1e),
	ColorNameMetaText:       rgb(0x5f, 0x63, 0x68),
	ColorNameAvatarText:     rgb(0xff, 0xff, 0xff),
	ColorNameSidebar:        rgb(0xf8, 0xfa, 0xfd),
	ColorNameBanner:         rgb(0xfe, 0xf7, 0xe0),
}

var darkPalette = palette{
	fynetheme.ColorNameBackground:          rgb(0x13, 0x13, 0x14),
	fynetheme.ColorNameForeground:          rgb(0xe3, 0xe3, 0xe3),
	fynetheme.ColorNamePrimary:             rgb(0xa8, 0xc7, 0xfa),
	fynetheme.ColorNameForegroundOnPrimary: rgb(0x06, 0x2e, 0x6f),
	fynetheme.ColorNameButton:              rgb(0x28, 0x2a, 0x2c),
	fynetheme.ColorNameDisabledButton:      rgb(0x24, 0x24, 0x24),
	fynetheme.ColorNameDisabled:            rgb(0x6f, 0x6f, 0x6f),
	fynetheme.ColorNameInputBackground:     rgb(0x28, 0x2a, 0x2c),
	fynetheme.ColorNameInputBorder:         rgba(0x00, 0x00, 0x00, 0x00),
	fynetheme.ColorNamePlaceHolder:         rgb(0x9a, 0xa0, 0xa6),
	fynetheme.ColorNameHover:               rgba(0xa8, 0xc7, 0xfa, 0x14),
	fynetheme.ColorNamePressed:             rgba(0xa8, 0xc7, 0xfa, 0x29),
	fynetheme.ColorNameFocus:               rgba(0xa8, 0xc7, 0xfa, 0x40),
	fynetheme.ColorNameSelection:           rgb(0x00, 0x4a, 0x77),
	fynetheme.ColorNameSeparator:           rgb(0x30, 0x30, 0x30),
	fynetheme.ColorNameScrollBar:           rgba(0xff, 0xff, 0xff, 0x40),
	fynetheme.ColorNameShadow:              rgba(0x00, 0x00, 0x00, 0x66),
	fynetheme.ColorNameHeaderBackground:    rgb(0x1e, 0x1f, 0x20),
	fynetheme.ColorNameMenuBackground:      rgb(0x1e, 0x1f, 0x20),
	fynetheme.ColorNameOverlayBackground:   rgb(0x1e, 0x1f, 0x20),
	fynetheme.ColorNameError:               rgb(0xf2, 0xb8, 0xb5),
	fynetheme.ColorNameWarning:             rgb(0xff, 0xb9, 0x5c),
	fynetheme.ColorNameSuccess:             rgb(0x6d, 0xd5, 0x8c),

	ColorNameBubbleIncoming: rgb(0x30, 0x30, 0x30),
	ColorNameBubbleOutgoing: rgb(0x00, 0x4a, 0x77),
	ColorNameBubbleFailed:   rgb(0xf2, 0xb8, 0xb5),
	ColorNameMetaText:       rgb(0xa8, 0xab, 0xaf),
	ColorNameAvatarText:     rgb(0xff, 0xff, 0xff),
	ColorNameSidebar:        rgb(0x1e, 0x1f, 0x20),
	ColorNameBanner:         rgb(0x4a, 0x3b, 0x12),
}
