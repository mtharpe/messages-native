package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
)

// listPaneFraction is the share of the width given to the conversation list.
const listPaneFraction = 0.34

// mainView is the two-pane layout: conversation list | thread + composer.
type mainView struct {
	backend  view.Backend
	root     *container.Split
	list     *conversationList
	pinned   *pinnedHeader
	thread   *threadView
	composer *composer
	menu     *fyne.Menu // the last context menu shown (tests read it)
	// afterOpen runs after a conversation opens (the shell relabels its menu).
	afterOpen func()
}

func newMainView(backend view.Backend, now func() time.Time, confirm confirmFunc) *mainView {
	v := &mainView{backend: backend, afterOpen: func() {}}
	v.thread = newThreadView(backend, now, confirm)
	v.composer = newComposer(backend)
	v.pinned = newPinnedHeader(v.openPinned, v.showPinMenu)
	v.list = newConversationList(now, v.pinned, v.openFromList, v.showPinMenu)
	photos := backendPhotos(backend)
	v.pinned.photo = photos
	v.list.photo = photos
	v.list.photos = config.AvatarsInList
	right := container.NewBorder(nil, v.composer.object(), nil, nil, v.thread.object())
	v.root = container.NewHSplit(v.list.object(), right)
	v.root.Offset = listPaneFraction
	v.composer.object().Hide()
	return v
}

func (v *mainView) object() fyne.CanvasObject { return v.root }

// setActivity tells the panes whom to tell about scrolling and typing.
func (v *mainView) setActivity(a activitySink) {
	v.list.activity = a
	v.thread.activity = a
	v.composer.activity = a
}

// openFromList opens a list row; the pinned header loses its highlight.
func (v *mainView) openFromList(conv domain.Conversation) {
	v.open(conv)
	v.pinned.update(v.pinned.pins, conv.ID)
}

// openPinned opens a pinned conversation; the list loses its selection.
func (v *mainView) openPinned(conv domain.Conversation) {
	v.list.clearSelection()
	v.open(conv)
	v.pinned.update(v.pinned.pins, conv.ID)
}

func (v *mainView) open(conv domain.Conversation) {
	defer v.afterOpen()
	v.thread.open(conv)
	v.composer.setConversation(conv.ID)
	v.composer.object().Show()
}

// updateConversations refreshes the list and the open thread's header; the
// thread closes when its conversation is gone (logout, wipe).
func (v *mainView) updateConversations(convs []domain.Conversation) {
	open := v.thread.convID()
	v.list.update(convs, v.backend.Pinned(), open)
	if open == "" {
		return
	}
	if conv, ok := v.list.conversation(open); ok {
		v.thread.updateConversation(conv)
		return
	}
	v.thread.close()
	v.composer.setConversation("")
	v.composer.object().Hide()
}

// avatarChanged shows a photo that has arrived, in a pin or a visible row.
func (v *mainView) avatarChanged(convID string) {
	v.pinned.avatarChanged(convID)
	v.list.avatarChanged(convID)
}

// threadChanged refreshes the thread if it is the open one.
func (v *mainView) threadChanged(convID string) {
	if convID == v.thread.convID() {
		v.thread.refresh(false)
	}
}

func (v *mainView) setPaired(paired bool) { v.composer.setPaired(paired) }
