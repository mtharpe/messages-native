package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
)

// listPaneFraction is the share of the width given to the conversation list.
const listPaneFraction = 0.34

// mainView is the two-pane layout: conversation list | thread + composer.
type mainView struct {
	backend  view.Backend
	root     *container.Split
	list     *conversationList
	thread   *threadView
	composer *composer
}

func newMainView(backend view.Backend, now func() time.Time, confirm confirmFunc) *mainView {
	v := &mainView{backend: backend}
	v.thread = newThreadView(backend, now, confirm)
	v.composer = newComposer(backend)
	v.list = newConversationList(now, v.open)
	right := container.NewBorder(nil, v.composer.object(), nil, nil, v.thread.object())
	v.root = container.NewHSplit(v.list.object(), right)
	v.root.Offset = listPaneFraction
	v.composer.object().Hide()
	return v
}

func (v *mainView) object() fyne.CanvasObject { return v.root }

func (v *mainView) open(conv domain.Conversation) {
	v.thread.open(conv)
	v.composer.setConversation(conv.ID)
	v.composer.object().Show()
}

// updateConversations refreshes the list and the open thread's header; the
// thread closes when its conversation is gone (logout, wipe).
func (v *mainView) updateConversations(convs []domain.Conversation) {
	v.list.update(convs)
	open := v.thread.convID()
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

// threadChanged refreshes the thread if it is the open one.
func (v *mainView) threadChanged(convID string) {
	if convID == v.thread.convID() {
		v.thread.refresh(false)
	}
}

func (v *mainView) setPaired(paired bool) { v.composer.setPaired(paired) }
