package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetheme "fyne.io/fyne/v2/theme"

	"messages-native/internal/domain"
	mntheme "messages-native/internal/ui/theme"
)

// conversationRow is one entry of the list: avatar, name, one-line snippet
// and relative time. Unread rows are bold.
type conversationRow struct {
	conv    domain.Conversation
	root    *fyne.Container
	avatar  *avatar
	name    *plainText
	snippet *plainText
	when    *plainText
}

func newConversationRow() *conversationRow {
	r := &conversationRow{
		avatar:  newAvatar(),
		name:    newPlainText(fynetheme.ColorNameForeground, fynetheme.SizeNameText).truncating(),
		snippet: newMetaText().truncating(),
		when:    newMetaText(),
	}
	r.snippet.seg.Style.SizeName = fynetheme.SizeNameText
	r.root = container.NewBorder(nil, nil,
		container.NewCenter(r.avatar), container.NewCenter(r.when.RichText),
		container.NewVBox(r.name.RichText, r.snippet.RichText))
	return r
}

// set fills the row. All text from the phone goes through cleanLine.
func (r *conversationRow) set(c domain.Conversation, now time.Time) {
	r.conv = c
	name := cleanLine(c.Name)
	r.avatar.set(c.ID, name)
	r.name.set(name, fynetheme.ColorNameForeground, c.Unread)
	snippetColor := fyne.ThemeColorName(mntheme.ColorNameMetaText)
	if c.Unread {
		snippetColor = fynetheme.ColorNameForeground
	}
	r.snippet.set(cleanLine(c.Preview), snippetColor, c.Unread)
	r.when.set(relativeTime(now, c.LastActivity), snippetColor, c.Unread)
}
