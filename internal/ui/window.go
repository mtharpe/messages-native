package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"

	"messages-native/internal/app/view"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	mntheme "messages-native/internal/ui/theme"
)

// Option customises RunWith.
type Option func(*runOptions)

type runOptions struct {
	extraMenus        []*fyne.Menu
	firstBenchmarkRow func(fyne.CanvasObject)
	// afterShow runs once the shell is in the window (WithScenario uses it).
	afterShow func(*shell)
}

// WithExtraMenus adds menus after the Account menu (the preview tool uses it).
func WithExtraMenus(menus ...*fyne.Menu) Option {
	return func(o *runOptions) { o.extraMenus = append(o.extraMenus, menus...) }
}

// RunWith opens the main window over backend and blocks until it closes.
func RunWith(backend view.Backend, opts ...Option) {
	var o runOptions
	for _, opt := range opts {
		opt(&o)
	}
	fyneApp := app.NewWithID(config.AppID)
	fyneApp.Settings().SetTheme(mntheme.New())
	window := fyneApp.NewWindow(config.WindowTitle)
	window.Resize(fyne.NewSize(config.WindowWidth, config.WindowHeight))
	s := newShell(backend, fyneRunner, time.Now)
	if o.firstBenchmarkRow != nil && s.main != nil {
		s.main.list.firstBenchmarkRow = o.firstBenchmarkRow
	}
	s.attach(window, o.extraMenus...)
	s.startIdleFlush(window)
	window.SetOnClosed(s.close)
	if o.afterShow != nil {
		o.afterShow(s)
	}
	window.ShowAndRun()
}

// shell switches the window content by state: the pairing screen iff
// unpaired, otherwise the two-pane view, which opens straight on the cached
// list (no spinner). Banners sit on top in both.
type shell struct {
	backend view.Backend
	run     runner
	now     func() time.Time

	root      *fyne.Container
	center    *fyne.Container
	banners   *bannerStack
	status    *statusBar
	pairing   *pairingView // nil unless shown; the only holder of the paste
	main      *mainView    // nil until first shown
	account   *accountMenu
	convMenu  *conversationMenu
	confirmer *confirmer   // danger confirmations; parented on attach
	idle      *idleFlusher // nil until the window shows (tests leave it nil)

	unsubscribe func()
}

func newShell(backend view.Backend, run runner, now func() time.Time) *shell {
	s := &shell{backend: backend, run: run, now: now}
	s.banners = newBannerStack()
	s.status = newStatusBar(backend)
	s.center = container.NewStack()
	s.root = container.NewBorder(s.banners.object(), s.status.object(), nil, nil, s.center)
	s.confirmer = &confirmer{}
	s.account = newAccountMenu(s)
	s.convMenu = newConversationMenu(s)
	s.unsubscribe = backend.Subscribe(func(c view.Change) {
		s.run(func() { s.handle(c) })
	})
	s.refreshStatus()
	return s
}

func (s *shell) object() fyne.CanvasObject { return s.root }

// attach puts the shell in a window: content, and the main menu with the
// Account menu first.
func (s *shell) attach(w fyne.Window, extraMenus ...*fyne.Menu) {
	s.confirmer.window = w
	w.SetContent(s.root)
	menus := append([]*fyne.Menu{s.account.menu, s.convMenu.menu}, extraMenus...)
	w.SetMainMenu(fyne.NewMainMenu(menus...))
}

// close runs when the window closes: stop listening, and drop any paste,
// held sign-in and emoji.
func (s *shell) close() {
	s.idle.stop()
	s.status.activity.Stop()
	s.unsubscribe()
	if s.pairing != nil {
		s.pairing.Close()
	}
}

// handle applies one change on the UI goroutine.
func (s *shell) handle(c view.Change) {
	defer s.convMenu.update()
	s.idle.note()
	switch c.Kind {
	case view.StatusChanged:
		s.refreshStatus()
	case view.ConversationsChanged:
		if s.main != nil {
			s.main.updateConversations(s.backend.Conversations())
		}
	case view.ThreadChanged:
		if s.main != nil {
			s.main.threadChanged(c.ConvID)
		}
	case view.AvatarChanged:
		if s.main != nil {
			s.main.avatarChanged(c.ConvID)
		}
	}
}

func (s *shell) refreshStatus() {
	st := s.backend.Status()
	s.banners.update(st)
	s.status.update(st)
	s.account.update(st)
	if st.Paired {
		s.showMain(st)
		return
	}
	s.showPairing()
	notice := ""
	if st.Cause == domain.CauseAuth {
		notice = view.GaiaSessionEndedText
		if st.PreservedCache {
			notice = view.GaiaSessionEndedRetainedCacheText
		}
	}
	s.pairing.setNotice(notice)
}

func (s *shell) showMain(st view.Status) {
	if s.pairing != nil {
		s.pairing.Close()
		s.pairing = nil
	}
	if s.main == nil {
		s.main = newMainView(s.backend, s.now, s.confirmer.ask)
		s.main.afterOpen = s.convMenu.update
		s.main.setActivity(s.noteActivity)
		s.main.updateConversations(s.backend.Conversations())
		s.center.Objects = []fyne.CanvasObject{s.main.object()}
		s.center.Refresh()
	}
	s.main.setStatus(st)
	s.status.object().Show()
}

func (s *shell) showPairing() {
	if s.pairing != nil {
		return
	}
	s.main = nil // drop the views of a wiped session
	s.pairing = newPairingView(s.backend, s.run, s.now)
	s.center.Objects = []fyne.CanvasObject{s.pairing.object()}
	s.center.Refresh()
	s.status.object().Hide()
}
