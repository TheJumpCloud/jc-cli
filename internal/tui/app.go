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
	scopes        []FrameScope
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
	a.nav.Push(s)
	a.scopes = append(a.scopes, scope)
	if m, ok := s.(frameMounter); ok {
		m.Mount(scope)
	}
}
func (a *App) currentScope() FrameScope {
	if len(a.scopes) == 0 {
		return FrameScope{}
	}
	return a.scopes[len(a.scopes)-1]
}
func (a *App) index(scope FrameScope) int {
	for i, s := range a.scopes {
		if s == scope {
			return i
		}
	}
	return -1
}
func (a *App) updateFrame(i int, msg tea.Msg) tea.Cmd {
	updated, cmd := a.nav.screens[i].Update(msg)
	a.nav.screens[i] = updated.(Screen)
	return scopeUpdateCmd(a.scopes[i], cmd)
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
	a.scopes = a.scopes[:len(a.scopes)-1]
}
func (a *App) disposeAll() {
	for i := len(a.nav.screens) - 1; i >= 0; i-- {
		if d, ok := a.nav.screens[i].(frameDisposer); ok {
			d.Dispose()
		}
	}
	a.nav.screens = nil
	a.scopes = nil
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
		var cmds []tea.Cmd
		switch m.msg.(type) {
		case PopScreenMsg, PushScreenMsg, ReplaceScreenMsg:
			g.transitions = append(g.transitions, routedMsg{m.scope, m.msg})
		default:
			result := scopeResult(m.scope, m.msg)
			if routed, ok := result.(routedMsg); ok {
				cmds = append(cmds, a.update(routed, FrameScope{}))
			} else if result != nil {
				cmds = append(cmds, func() tea.Msg { return result })
			}
		}
		if g.remaining == 0 {
			for _, transition := range g.transitions {
				cmds = append(cmds, a.update(transition, FrameScope{}))
			}
		}
		return tea.Batch(cmds...)
	}
	if m, ok := msg.(routedMsg); ok {
		origin = m.scope
		msg = m.msg
		if a.index(origin) < 0 {
			return nil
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
			if a.nav.Current() != nil && a.nav.Current().Title() == "Help" {
				return scopeCmd(a.currentScope(), func() tea.Msg { return PopScreenMsg{} })
			}
			if a.NewHelpScreen != nil {
				return scopeCmd(a.currentScope(), func() tea.Msg { return PushScreenMsg{Screen: a.NewHelpScreen()} })
			}
		}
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
		return tea.Batch(cmds...)
	case ReplaceScreenMsg:
		s := a.nav.Current()
		old := a.currentScope()
		if d, ok := s.(frameDisposer); ok {
			d.Dispose()
		}
		delete(a.pending, old)
		a.nav.screens = a.nav.screens[:a.nav.Depth()-1]
		a.scopes = a.scopes[:len(a.scopes)-1]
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
		return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return ClearFlashMsg{ID: id} })
	case ClearFlashMsg:
		if m.ID == a.flashID {
			a.statusBar.Flash = ""
		}
		return nil
	case RefreshListMsg:
		var cmds []tea.Cmd
		for i := range a.nav.screens {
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
