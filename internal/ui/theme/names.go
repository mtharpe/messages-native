package theme

import "fyne.io/fyne/v2"

// Custom colour names used by our widgets on top of the Fyne set.
const (
	// ColorNameBubbleIncoming fills the bubbles of received messages.
	ColorNameBubbleIncoming fyne.ThemeColorName = "mn.bubbleIncoming"
	// ColorNameBubbleOutgoing fills the bubbles of our own messages.
	ColorNameBubbleOutgoing fyne.ThemeColorName = "mn.bubbleOutgoing"
	// ColorNameBubbleFailed outlines a message that could not be sent.
	ColorNameBubbleFailed fyne.ThemeColorName = "mn.bubbleFailed"
	// ColorNameMetaText is the colour of timestamps, snippets and status lines.
	ColorNameMetaText fyne.ThemeColorName = "mn.metaText"
	// ColorNameAvatarText is the colour of the initials on an avatar.
	ColorNameAvatarText fyne.ThemeColorName = "mn.avatarText"
	// ColorNameSidebar is the background of the conversation list pane.
	ColorNameSidebar fyne.ThemeColorName = "mn.sidebar"
	// ColorNameBanner is the background of warning banners.
	ColorNameBanner fyne.ThemeColorName = "mn.banner"
)

// Custom size names.
const (
	// SizeNameBubbleRadius is the corner radius of message bubbles.
	SizeNameBubbleRadius fyne.ThemeSizeName = "mn.bubbleRadius"
	// SizeNameAvatar is the diameter of a conversation-row avatar.
	SizeNameAvatar fyne.ThemeSizeName = "mn.avatar"
	// SizeNameBubblePadding is the space between a bubble edge and its text.
	SizeNameBubblePadding fyne.ThemeSizeName = "mn.bubblePadding"
	// SizeNamePinnedAvatar is the diameter of a pinned-conversation avatar.
	SizeNamePinnedAvatar fyne.ThemeSizeName = "mn.pinnedAvatar"
	// SizeNameUnreadDot is the diameter of the unread badge on an avatar.
	SizeNameUnreadDot fyne.ThemeSizeName = "mn.unreadDot"
	// SizeNameUnreadDotRadius is half of SizeNameUnreadDot (a round badge).
	SizeNameUnreadDotRadius fyne.ThemeSizeName = "mn.unreadDotRadius"
)
