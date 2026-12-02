package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"messages-native/internal/app/view"
	"messages-native/internal/domain"
	"messages-native/internal/ui/preview"
)

// Paging numbers from ADR §11.7, as the preview applies them.
const (
	testPage      = 50
	testWindowCap = 200
	testHistory   = 400
)

func testConversation(id, name string, unread bool) domain.Conversation {
	return domain.Conversation{ID: id, Name: name, Preview: "hello", Unread: unread, LastActivity: fixedNow.Add(-time.Hour)}
}

func lastMessage(tv *threadView) domain.Message {
	for i := len(tv.items) - 1; i >= 0; i-- {
		if tv.items[i].kind == itemMessage {
			return tv.items[i].msg
		}
	}
	return domain.Message{}
}

func messageCount(tv *threadView) int {
	n := 0
	for _, it := range tv.items {
		if it.kind == itemMessage {
			n++
		}
	}
	return n
}

func TestBubblesSides(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	h.openFirst()
	h.queue.drain()
	var sawMine, sawTheirs bool
	for _, row := range renderedRows(h.window) {
		if row.item.kind != itemMessage || row.bubble.Hidden {
			continue
		}
		mid := row.bubble.Position().X + row.bubble.Size().Width/2
		half := row.root.Size().Width / 2
		if row.item.msg.FromMe {
			sawMine = true
			if mid < half {
				t.Errorf("our bubble on the left: %q", row.item.msg.Text)
			}
		} else {
			sawTheirs = true
			if mid > half {
				t.Errorf("incoming bubble on the right: %q", row.item.msg.Text)
			}
		}
	}
	if !sawMine || !sawTheirs {
		t.Fatalf("expected both kinds of bubble on screen (mine=%v theirs=%v)", sawMine, sawTheirs)
	}
}

func TestSendWithEnter(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	c := h.shell.main.composer
	if !c.send.Disabled() {
		t.Fatal("Send enabled with an empty draft")
	}
	test.Type(c.entry, "hi there")
	if c.send.Disabled() {
		t.Fatal("Send disabled with text while paired")
	}
	c.entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if c.entry.Text != "" {
		t.Fatalf("composer not cleared: %q", c.entry.Text)
	}
	h.waitFor("the message delivered", func() bool {
		m := lastMessage(tv)
		return m.Text == "hi there" && m.Status == domain.StatusDelivered
	})
}

func TestShiftEnterAddsNewLine(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	before := messageCount(tv)
	c := h.shell.main.composer
	test.Type(c.entry, "line one")
	c.entry.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	c.entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	c.entry.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	if !strings.Contains(c.entry.Text, "\n") {
		t.Fatalf("Shift+Enter did not insert a new line: %q", c.entry.Text)
	}
	h.queue.drain()
	if messageCount(tv) != before {
		t.Fatal("Shift+Enter sent the message")
	}
}

func TestWhitespaceIsNotSent(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	before := messageCount(tv)
	c := h.shell.main.composer
	test.Type(c.entry, "   ")
	c.entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	h.queue.drain()
	if messageCount(tv) != before || !c.send.Disabled() {
		t.Fatal("a blank message must not be sent")
	}
}

func TestComposerDisabledWhenUnpaired(t *testing.T) {
	newThemedApp(t)
	b := preview.New(preview.Options{})
	t.Cleanup(func() { _ = b.Close() })
	c := newComposer(b)
	c.setConversation("conv-1")
	c.setStatus(view.Status{})
	if !c.entry.Disabled() || !c.send.Disabled() {
		t.Fatal("composer must be disabled while unpaired")
	}
	c.setStatus(view.Status{Paired: true, State: domain.StateReady})
	if c.entry.Disabled() {
		t.Fatal("composer must be enabled while paired, even offline")
	}
}

func TestPausedComposerBlocksSendAndShowsHint(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	c := h.shell.main.composer
	c.entry.SetText("draft")
	before := messageCount(tv)
	h.backend.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseDisplaced)
	h.waitFor("paused composer", func() bool {
		return c.entry.Disabled() && c.send.Disabled() && !c.hint.Hidden &&
			c.hint.Text == view.PausedComposerHint
	})
	c.submit()
	h.queue.drain()
	if messageCount(tv) != before || c.entry.Text != "draft" {
		t.Fatal("paused composer sent or lost the draft")
	}
	h.backend.SetState(domain.StateTakingOver)
	h.waitFor("composer disabled during take-over", func() bool {
		return c.entry.Disabled() && c.send.Disabled() && c.hint.Text == statusTakingOver
	})
	h.backend.SetState(domain.StateReady)
	h.waitFor("composer enabled after take-over", func() bool {
		return !c.entry.Disabled() && c.hint.Hidden && c.entry.Text == "draft"
	})
}

func TestComposerKeepsDraftIfBackendPausesBeforeUIUpdate(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	c := h.shell.main.composer
	c.entry.SetText("keep this draft")
	before := messageCount(tv)
	changed := make(chan struct{}, 1)
	unsubscribe := h.backend.Subscribe(func(change view.Change) {
		if change.Kind == view.StatusChanged {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	})
	defer unsubscribe()
	h.backend.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseDisplaced)
	select {
	case <-changed: // the backend is paused; the shell's UI callback is still queued
	case <-time.After(waitTimeout):
		t.Fatal("backend did not pause")
	}
	if c.paused {
		t.Fatal("test must catch the status before the UI callback")
	}
	c.submit()
	if c.entry.Text != "keep this draft" || messageCount(tv) != before {
		t.Fatal("stale UI status discarded a draft or queued a send")
	}
}

func TestComposerKeepsDraftWhenSendRejectsAfterStatusCheck(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	c := h.shell.main.composer
	c.entry.SetText("keep after rejected send")
	before := messageCount(tv)
	h.backend.beforeSend = func() {
		changed := make(chan struct{}, 1)
		unsubscribe := h.backend.Subscribe(func(change view.Change) {
			if change.Kind == view.StatusChanged {
				select {
				case changed <- struct{}{}:
				default:
				}
			}
		})
		defer unsubscribe()
		h.backend.SetStateWithCause(domain.StateActiveElsewhere, domain.CauseDisplaced)
		select {
		case <-changed:
		case <-time.After(waitTimeout):
			t.Fatal("backend did not pause inside Send")
		}
	}
	c.submit()
	if c.entry.Text != "keep after rejected send" || messageCount(tv) != before {
		t.Fatal("rejected send lost the draft or queued a message")
	}
	h.queue.drain()
	if !c.entry.Disabled() {
		t.Fatal("composer remained enabled after the paused status arrived")
	}
}

func TestOfflineSendIsQueuedThenDelivered(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.backend.SetState(domain.StateReconnecting)
	h.waitFor("Reconnecting", func() bool { return h.shell.status.label.Text == statusReconnecting })
	c := h.shell.main.composer
	if c.entry.Disabled() {
		t.Fatal("composer disabled while offline")
	}
	test.Type(c.entry, "later")
	c.submit()
	h.waitFor("Queued", func() bool { m := lastMessage(tv); return m.Text == "later" && m.Status == domain.StatusQueued })
	h.backend.SetState(domain.StateReady)
	h.waitFor("delivered after reconnect", func() bool {
		m := lastMessage(tv)
		return m.Text == "later" && m.Status == domain.StatusDelivered
	})
}

func TestFailedMessageResendAndDelete(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	c := h.shell.main.composer

	h.backend.FailNextSend()
	test.Type(c.entry, "oops")
	c.submit()
	h.waitFor("Failed", func() bool { return lastMessage(tv).Status == domain.StatusFailed })
	row := renderedRowFor(h.window, tv.items[len(tv.items)-1])
	if row == nil || row.actions.Hidden {
		t.Fatal("Resend/Delete not shown on a failed message")
	}
	if row.meta.seg.Text != statusTextFailed {
		t.Fatalf("status line = %q", row.meta.seg.Text)
	}
	tv.resend(lastMessage(tv))
	h.waitFor("delivered after Resend", func() bool { return lastMessage(tv).Status == domain.StatusDelivered })

	h.backend.FailNextSend()
	test.Type(c.entry, "drop me")
	c.submit()
	h.waitFor("Failed again", func() bool { return lastMessage(tv).Status == domain.StatusFailed })
	before := messageCount(tv)
	tv.drop(lastMessage(tv))
	h.waitFor("the failed message gone", func() bool { return messageCount(tv) == before-1 })
}

func TestIncomingScrollsToBottom(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, HistoryPerConv: testHistory})
	tv := h.openFirst()
	if err := h.backend.Receive(tv.convID(), "newest"); err != nil {
		t.Fatal(err)
	}
	h.waitFor("the new message", func() bool { return lastMessage(tv).Text == "newest" })
	h.queue.drain()
	bottom := offsetOf(tv.heights, len(tv.heights)) - tv.list.Size().Height
	if tv.list.GetScrollOffset() < bottom-float32(len(tv.heights)) {
		t.Fatalf("not at the bottom: offset %v, bottom %v", tv.list.GetScrollOffset(), bottom)
	}
}

func TestPagingKeepsWindowCapped(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true, HistoryPerConv: testHistory})
	tv := h.openFirst()
	h.waitFor("the first page", func() bool { return messageCount(tv) == testPage })
	if tv.items[0].kind != itemLoadOlder {
		t.Fatal("no loading row above a long thread")
	}
	for range testHistory/testPage + 2 {
		before := tv.items[firstMessageIndex(tv.items)].key()
		if tv.items[0].kind != itemLoadOlder {
			break
		}
		tv.list.ScrollToTop()
		h.waitFor("an older page", func() bool {
			return tv.items[firstMessageIndex(tv.items)].key() != before
		})
		if n := messageCount(tv); n > testWindowCap {
			t.Fatalf("%d messages in the window, cap is %d", n, testWindowCap)
		}
	}
	if tv.items[0].kind == itemLoadOlder {
		t.Fatal("never reached the oldest message")
	}
	if tv.items[len(tv.items)-1].kind != itemLoadNewer {
		t.Fatal("no loading row below after dropping the newest pages")
	}
	if n := len(renderedRows(h.window)); n == 0 || n > testPage {
		t.Fatalf("%d rendered rows for %d items: the list is not virtualised", n, len(tv.items))
	}
}

func TestBodyIsPlainText(t *testing.T) {
	newThemedApp(t)
	m := newBubbleMeasurer()
	row := newMessageRow(m, func(domain.Message) {}, func(domain.Message) {})
	body := "![pixel](https://tracker.example/p.png) **bold** <b>x</b> https://example.org"
	row.set(threadItem{kind: itemMessage, msg: domain.Message{Text: body, Timestamp: fixedNow}}, fixedNow)
	if row.body.Text != body {
		t.Fatalf("body changed: %q", row.body.Text)
	}
}

func TestThreadTextCleanedOnce(t *testing.T) {
	items := buildItems([]domain.Message{{ID: "m", Text: "a‮b", SenderName: "x\ny"}}, false, false, true)
	if items[0].msg.Text != "ab" || items[0].msg.SenderName != "x y" {
		t.Fatalf("not cleaned: %+v", items[0].msg)
	}
}

func TestShiftResetOnFocusLost(t *testing.T) {
	newThemedApp(t)
	sent := 0
	e := newSubmitEntry(func() { sent++ })
	test.NewTempWindow(t, e)
	e.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	e.FocusLost() // Shift released while the window was unfocused
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if sent != 1 {
		t.Fatal("Enter must send after focus loss resets Shift")
	}
}

func TestAvatarUsesCleanName(t *testing.T) {
	newThemedApp(t)
	row := newConversationRow()
	row.set(testConversation("c", "‮​Zed", false), fixedNow)
	if row.avatar.initials != "Z" {
		t.Fatalf("initials = %q", row.avatar.initials)
	}
}

func TestUnconfirmedAsksBeforeResend(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	c := h.shell.main.composer
	h.backend.UnconfirmNextSend()
	c.entry.SetText("did it go?")
	c.submit()
	h.waitFor("Unconfirmed", func() bool { return lastMessage(tv).Status == domain.StatusUnconfirmed })
	row := renderedRowFor(h.window, tv.items[len(tv.items)-1])
	if row == nil || row.actions.Hidden || row.meta.seg.Text != statusTextUnsure {
		t.Fatal("Unconfirmed must show its marker with Resend and Delete")
	}
	if h.backend.PendingOutbox() != 1 {
		t.Fatal("Unconfirmed must count as pending")
	}

	tv.resend(lastMessage(tv))
	d := h.shell.confirmer.dialog
	if d == nil || h.shell.confirmer.body != resendBody {
		t.Fatal("Resend of an Unconfirmed message must ask first")
	}
	d.Dismiss()
	h.queue.drain()
	if lastMessage(tv).Status != domain.StatusUnconfirmed {
		t.Fatal("cancelled Resend still sent")
	}
	tv.resend(lastMessage(tv))
	h.shell.confirmer.dialog.Confirm()
	h.waitFor("delivered after confirmed Resend", func() bool { return lastMessage(tv).Status == domain.StatusDelivered })
}

func TestFailedResendDoesNotAsk(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.backend.FailNextSend()
	h.shell.main.composer.entry.SetText("x")
	h.shell.main.composer.submit()
	h.waitFor("Failed", func() bool { return lastMessage(tv).Status == domain.StatusFailed })
	tv.resend(lastMessage(tv))
	if h.shell.confirmer.dialog != nil {
		t.Fatal("Resend of a Failed message must not ask")
	}
	h.waitFor("delivered", func() bool { return lastMessage(tv).Status == domain.StatusDelivered })
}

func TestDeleteUnconfirmed(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.backend.UnconfirmNextSend()
	h.shell.main.composer.entry.SetText("gone")
	h.shell.main.composer.submit()
	h.waitFor("Unconfirmed", func() bool { return lastMessage(tv).Status == domain.StatusUnconfirmed })
	before := messageCount(tv)
	tv.drop(lastMessage(tv))
	h.waitFor("removed", func() bool { return messageCount(tv) == before-1 })
}

// QA #16: a status-only change must redraw the changed row, not rebuild the
// whole list (a full List.Refresh rebinds every visible row).
func TestStatusChangeDoesNotRebuildRows(t *testing.T) {
	h := newHarness(t, preview.Options{Paired: true})
	tv := h.openFirst()
	h.queue.drain()
	h.backend.SetState(domain.StateReconnecting)
	h.waitFor("Reconnecting", func() bool { return h.shell.status.label.Text == statusReconnecting })
	h.shell.main.composer.entry.SetText("queued then sent")
	h.shell.main.composer.submit()
	h.waitFor("queued", func() bool { return lastMessage(tv).Status == domain.StatusQueued })
	h.queue.drain()
	before := tv.fullRefreshes
	h.backend.SetState(domain.StateReady) // Queued -> Sending -> Sent -> Delivered, same rows
	h.waitFor("delivered", func() bool { return lastMessage(tv).Status == domain.StatusDelivered })
	h.queue.drain()
	if tv.fullRefreshes != before {
		t.Fatalf("status updates caused %d full list rebuilds", tv.fullRefreshes-before)
	}
	row := renderedRowFor(h.window, tv.items[len(tv.items)-1])
	if row == nil || row.meta.seg.Text == statusTextQueued {
		t.Fatal("the changed row was not redrawn")
	}
}
