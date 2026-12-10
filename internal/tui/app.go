package tui

import (
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// App is the top-level Bubbletea model.
type App struct {
	nav           NavStack
	epoch, nextID uint64
	pending       map[FrameScope][]tea.Msg
	statusBar     component.StatusBar
	session       *session.Session
	flashID       uint64
	width, height int
	quitting      bool
	NewHelpScreen func() Screen
}

func NewApp(homeScreen Screen, sessions ...*session.Session) *App {
	a := &App{epoch: nextEpoch.Add(1), pending: make(map[FrameScope][]tea.Msg)}
	if len(sessions) > 0 {
		a.session = sessions[0]
	}
	a.mount(homeScreen)
	return a
}

func (a *App) mount(s Screen) {
	AttachSession(s, a.session)
	a.nextID++
	scope := FrameScope{epoch: a.epoch, id: a.nextID}
	a.nav.frames = append(a.nav.frames, navFrame{screen: s, scope: scope})
	if m, ok := s.(frameMounter); ok {
		m.Mount(scope)
	}
}
func (a *App) currentScope() FrameScope {
	if len(a.nav.frames) == 0 {
		return FrameScope{}
	}
	return a.nav.frames[len(a.nav.frames)-1].scope
}
func (a *App) index(scope FrameScope) int {
	for i, frame := range a.nav.frames {
		if frame.scope == scope {
			return i
		}
	}
	return -1
}
func (a *App) updateFrame(i int, msg tea.Msg) tea.Cmd {
	updated, cmd := a.nav.frames[i].screen.Update(msg)
	a.nav.frames[i].screen = updated.(Screen)
	_, intent := msg.(tea.KeyMsg)
	return scopeUpdateIntentCmd(a.nav.frames[i].scope, cmd, intent)
}
func (a *App) sizeCurrent() tea.Cmd {
	if a.nav.Depth() == 0 {
		return nil
	}
	return a.updateFrame(a.nav.Depth()-1, tea.WindowSizeMsg{Width: a.width, Height: a.height})
}
func (a *App) unmount() {
	s := a.nav.Current()
	scope := a.currentScope()
	if d, ok := s.(frameDisposer); ok {
		d.Dispose()
	}
	delete(a.pending, scope)
	a.nav.Pop()
}
func (a *App) disposeAll() {
	for i := len(a.nav.frames) - 1; i >= 0; i-- {
		if d, ok := a.nav.frames[i].screen.(frameDisposer); ok {
			d.Dispose()
		}
	}
	a.nav.frames = nil
	clear(a.pending)
}
func (a *App) Init() tea.Cmd {
	if s := a.nav.Current(); s != nil {
		return scopeCmd(a.currentScope(), s.Init())
	}
	return nil
}
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return a, a.update(msg, FrameScope{})
}
func (a *App) update(msg tea.Msg, origin FrameScope) tea.Cmd {
	if m, ok := msg.(groupMsg); ok {
		g := m.group
		g.remaining--
		if batch, ok := m.msg.(tea.BatchMsg); ok {
			g.remaining += len(batch)
			cmds := make([]tea.Cmd, 0, len(batch))
			for _, cmd := range batch {
				cmds = append(cmds, groupCmd(g, m.scope, cmd))
			}
			return tea.Batch(cmds...)
		}
		// Sibling completion notifications survive a transition from this group.
		if a.index(m.scope) < 0 && g.transitioned {
			switch m.msg.(type) {
			case FlashMsg, RefreshListMsg:
				return a.update(m.msg, FrameScope{})
			}
		}
		before := a.index(m.scope)
		result := scopeResult(m.scope, m.msg)
		if routed, ok := result.(routedMsg); ok {
			routed.intent = g.intent
			cmd := a.update(routed, FrameScope{})
			if before >= 0 && a.index(m.scope) < 0 {
				g.transitioned = true
			}
			return cmd
		}
		if result != nil {
			return func() tea.Msg { return result }
		}
		return nil
	}
	if m, ok := msg.(routedMsg); ok {
		origin = m.scope
		msg = m.msg
		if a.index(origin) < 0 {
			return nil
		}
		if m.intent && origin != a.currentScope() {
			switch msg.(type) {
			case PushScreenMsg, PopScreenMsg, ReplaceScreenMsg, FlashMsg:
				return nil
			}
		}
	}
	if origin.id != 0 {
		switch msg.(type) {
		case PushScreenMsg, PopScreenMsg, ReplaceScreenMsg, FlashMsg, ScopedEngineMsg:
			if origin != a.currentScope() {
				a.pending[origin] = append(a.pending[origin], msg)
				return nil
			}
		}
	}
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		a.statusBar.Width = m.Width
		return a.sizeCurrent()
	case tea.KeyMsg:
		textActive := false
		if s, ok := a.nav.Current().(TextInputScreen); ok {
			textActive = s.TextInputActive()
		}
		if (key.Matches(m, GlobalKeyMap.Quit) && !textActive) || m.String() == "ctrl+c" {
			a.quitting = true
			a.disposeAll()
			return tea.Quit
		}
		if key.Matches(m, GlobalKeyMap.Help) && !textActive {
			if a.nav.Depth() > 0 && a.nav.frames[a.nav.Depth()-1].help {
				return scopeCmd(a.currentScope(), func() tea.Msg { return PopScreenMsg{} })
			}
			if a.NewHelpScreen != nil {
				return scopeCmd(a.currentScope(), func() tea.Msg { return helpPushMsg{screen: a.NewHelpScreen()} })
			}
		}
	case helpPushMsg:
		cmd := a.update(PushScreenMsg{Screen: m.screen}, origin)
		a.nav.frames[a.nav.Depth()-1].help = true
		return cmd
	case PushScreenMsg:
		var cover tea.Cmd
		if c, ok := a.nav.Current().(frameCoverer); ok {
			cover = scopeCmd(a.currentScope(), c.Cover())
		}
		a.mount(m.Screen)
		size := a.sizeCurrent()
		init := scopeCmd(a.currentScope(), a.nav.Current().Init())
		return tea.Batch(cover, size, init)
	case PopScreenMsg:
		if a.nav.Depth() <= 1 {
			a.quitting = true
			a.disposeAll()
			return tea.Quit
		}
		a.unmount()
		var reveal tea.Cmd
		if r, ok := a.nav.Current().(frameRevealer); ok {
			reveal = scopeCmd(a.currentScope(), r.Reveal())
		}
		scope := a.currentScope()
		pending := a.pending[scope]
		delete(a.pending, scope)
		cmds := []tea.Cmd{a.sizeCurrent(), reveal}
		for _, p := range pending {
			p := p
			cmds = append(cmds, func() tea.Msg { return scope.Wrap(p) })
		}
		return tea.Sequence(cmds...)
	case ReplaceScreenMsg:
		s := a.nav.Current()
		old := a.currentScope()
		if d, ok := s.(frameDisposer); ok {
			d.Dispose()
		}
		delete(a.pending, old)
		a.nav.frames = a.nav.frames[:a.nav.Depth()-1]
		a.mount(m.Screen)
		size := a.sizeCurrent()
		init := scopeCmd(a.currentScope(), a.nav.Current().Init())
		return tea.Batch(size, init)
	case ScopedEngineMsg:
		if m.Command == nil {
			return nil
		}
		return m.Command(origin)
	case FlashMsg:
		a.flashID++
		id := a.flashID
		a.statusBar.Flash = m.Text
		a.statusBar.Severity = m.Severity
		return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return ClearFlashMsg{ID: id} })
	case ClearFlashMsg:
		if m.ID == a.flashID {
			a.statusBar.Flash = ""
		}
		return nil
	case RefreshListMsg:
		var cmds []tea.Cmd
		for i := range a.nav.frames {
			cmds = append(cmds, a.updateFrame(i, m))
		}
		return tea.Batch(cmds...)
	}
	i := a.nav.Depth() - 1
	if origin.id != 0 {
		i = a.index(origin)
	}
	if i >= 0 {
		return a.updateFrame(i, msg)
	}
	return nil
}

func (a *App) View() string {
	if a.quitting {
		return ""
	}

	screen := a.nav.Current()
	if screen == nil {
		return ""
	}

	// Update statusbar.
	a.statusBar.Breadcrumbs = a.nav.Breadcrumbs()
	a.statusBar.Help = a.helpText()

	content := screen.View()

	return content + "\n" + a.statusBar.View()
}

func (a *App) helpText() string {
	base := "esc:back  ?:help"
	if sk, ok := a.nav.Current().(StandardKeysProvider); ok {
		if keys := sk.StandardKeys(); keys != "" {
			base = "esc:back  " + keys + "  ?:help"
		}
	}
	if a.nav.Depth() <= 1 {
		base = "q:quit  d:dashboard  b:bookmark  /:filter  enter:open  ?:help"
	}

	// A screen's own keys come first: they are the ones the operator cannot
	// guess from the standard set.
	if hp, ok := a.nav.Current().(HelpProvider); ok {
		if extra := hp.HelpKeys(); extra != "" {
			return extra + "  ·  " + base
		}
	}
	return base
}
