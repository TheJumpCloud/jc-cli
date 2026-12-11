package tui

import (
	"reflect"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// DirtyScreen prevents shell navigation from discarding an unsaved draft.
type DirtyScreen interface{ Dirty() bool }

type homeMsg struct{}

// InstallGlobal adds a shell action. Only installed and enabled actions appear in help.
// Install before running the program, on the same goroutine as the App.
func (a *App) InstallGlobal(b binding.Binding) { a.globals = append(a.globals, b) }

// BrowseMode reports whether shell browse shortcuts are safe to use.
func (a *App) BrowseMode() bool { return a.browsing() }

func (a *App) browsing() bool {
	if a.nav.Current() == nil || confirming(a.nav.Current()) {
		return false
	}
	if s, ok := a.nav.Current().(TextInputScreen); ok && s.TextInputActive() {
		return false
	}
	return true
}

// SafeToLeaveScreen marks a screen whose busy state is only a read in flight.
// Leaving it just drops the stale result, so it must not trap the user, while
// a screen that is writing or holds a draft still blocks leaving.
type SafeToLeaveScreen interface{ SafeToLeave() bool }

func leaveSafe(s Screen) bool {
	l, ok := s.(SafeToLeaveScreen)
	return ok && l.SafeToLeave()
}

// writing reports a frame whose write is in flight. Leaving would discard the
// result (no flash, no list refresh), so every leave path refuses until it lands.
func (a *App) writing(frames []navFrame) bool {
	for _, f := range frames {
		if b, ok := f.screen.(BusyScreen); ok && b.Busy() && !leaveSafe(f.screen) {
			return true
		}
	}
	return false
}

func (a *App) canLeave() bool {
	if a.writing(a.nav.frames[1:]) {
		return false
	}
	for _, frame := range a.nav.frames[1:] {
		if s, ok := frame.screen.(DirtyScreen); ok {
			if s.Dirty() {
				return false
			}
		} else if _, ok := frame.screen.(TextInputScreen); ok {
			// Legacy editors have no dirty contract yet; conservatively preserve drafts.
			name := reflect.Indirect(reflect.ValueOf(frame.screen)).Type().Name()
			if strings.Contains(name, "FormScreen") || strings.Contains(name, "AuthoringScreen") || strings.Contains(name, "EditorScreen") {
				return false
			}
		}
	}
	return true
}

func flashCmdMsg(text string) tea.Cmd {
	return func() tea.Msg { return FlashMsg{Text: text, Severity: component.Warn} }
}

// refuseLeave is the one guard for quit, back, home and key-driven pops. It
// returns a flash command when leaving is not allowed, else nil. ctrl+c skips
// it. Decision: a write in flight refuses quit instead of deferring it; the
// wait is short and ctrl+c remains the explicit hard quit.
func (a *App) refuseLeave(quitting bool) tea.Cmd {
	if a.writing(a.nav.frames) {
		return flashCmdMsg("Delete in progress, wait for it to finish (ctrl+c quits now)")
	}
	if !quitting && !a.canLeave() {
		return flashCmdMsg("Finish work or save the draft before leaving")
	}
	return nil
}

func (a *App) leave(home bool) tea.Cmd {
	if c := a.refuseLeave(false); c != nil {
		return c
	}
	if home {
		return func() tea.Msg { return homeMsg{} }
	}
	return func() tea.Msg { return PopScreenMsg{} }
}

func (a *App) installDefaults() {
	a.InstallGlobal(binding.Binding{Key: key.NewBinding(key.WithKeys("f1"), key.WithHelp("F1", "help")), Group: "Global", Priority: 100, Handler: func() tea.Cmd {
		groups := a.helpGroups()
		return func() tea.Msg { return helpPushMsg{screen: &appHelpScreen{modal: component.HelpModal{Groups: groups}}} }
	}})
	a.InstallGlobal(binding.Binding{Key: key.NewBinding(key.WithKeys("?"), key.WithHelp("", "")), Group: "Global", Enabled: a.browsing, Handler: func() tea.Cmd {
		groups := a.helpGroups()
		return func() tea.Msg { return helpPushMsg{screen: &appHelpScreen{modal: component.HelpModal{Groups: groups}}} }
	}})
	a.InstallGlobal(binding.Binding{Key: key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")), Group: "Global", Priority: 10, Enabled: a.browsing, Handler: func() tea.Cmd {
		if c := a.refuseLeave(true); c != nil {
			return c
		}
		a.quitting = true
		a.disposeAll()
		return tea.Quit
	}})
	a.InstallGlobal(binding.Binding{Key: key.NewBinding(key.WithKeys("ctrl+o"), key.WithHelp("ctrl+o", "back")), Group: "Global", Priority: 20, Enabled: func() bool { return a.browsing() && a.nav.Depth() > 1 }, Handler: func() tea.Cmd { return a.leave(false) }})
	a.InstallGlobal(binding.Binding{Key: key.NewBinding(key.WithKeys("H"), key.WithHelp("H", "home")), Group: "Global", Priority: 15, Enabled: func() bool { return a.browsing() && a.nav.Depth() > 1 }, Handler: func() tea.Cmd { return a.leave(true) }})
}

func (a *App) screenBindings() BindingMap {
	if p, ok := a.nav.Current().(BindingProvider); ok {
		return p.Bindings()
	}
	return nil
}
func (a *App) activeBindings() BindingMap {
	if a.nav.Depth() > 0 && a.nav.frames[a.nav.Depth()-1].help {
		return nil
	}
	out := append(BindingMap{}, a.screenBindings()...)
	return append(out, a.globals...)
}
func (a *App) helpGroups() []component.HelpGroup {
	var out []component.HelpGroup
	index := make(map[string]int)
	for _, b := range a.activeBindings() {
		if !b.Active() {
			continue
		}
		h := b.Key.Help()
		if h.Key == "" || h.Desc == "" {
			continue
		}
		group := b.Group
		if group == "" {
			group = "Screen"
		}
		i, ok := index[group]
		if !ok {
			i = len(out)
			index[group] = i
			out = append(out, component.HelpGroup{Title: group})
		}
		out[i].Bindings = append(out[i].Bindings, b.Key)
	}
	return out
}
func (a *App) routeKey(m tea.KeyMsg) tea.Cmd {
	if m.Type == tea.KeyCtrlC {
		a.quitting = true
		a.disposeAll()
		return tea.Quit
	}
	if a.nav.Depth() == 0 {
		return nil
	}
	if a.nav.frames[a.nav.Depth()-1].help {
		return a.updateFrame(a.nav.Depth()-1, m)
	}
	// F1 remains available even in a modal or text field.
	if m.Type == tea.KeyF1 {
		cmd, _ := BindingMap(a.globals).Dispatch(m)
		return scopeUpdateIntentCmd(a.currentScope(), cmd, true)
	}
	if confirming(a.nav.Current()) {
		if cmd, ok := a.screenBindings().Dispatch(m); ok {
			return scopeUpdateIntentCmd(a.currentScope(), cmd, true)
		}
		return a.updateFrame(a.nav.Depth()-1, m)
	}
	if a.browsing() {
		// Dashboard has not migrated to bindings: its settings key moved to , and c stays as an alias.
		if reflect.Indirect(reflect.ValueOf(a.nav.Current())).Type().Name() == "DashboardScreen" && (m.String() == "," || m.String() == "c") {
			cmd := a.updateFrame(a.nav.Depth()-1, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
			if m.String() == "c" {
				return tea.Batch(cmd, a.update(FlashMsg{Text: "Settings moved to ,"}, FrameScope{}))
			}
			return cmd
		}
	}
	if cmd, ok := a.screenBindings().Dispatch(m); ok {
		return scopeUpdateIntentCmd(a.currentScope(), cmd, true)
	}
	if cmd, ok := BindingMap(a.globals).Dispatch(m); ok {
		return scopeUpdateIntentCmd(a.currentScope(), cmd, true)
	}
	return a.updateFrame(a.nav.Depth()-1, m)
}

// appHelpScreen is a covered frame: scoped results still reach the underlying screen.
type appHelpScreen struct{ modal component.HelpModal }

func (*appHelpScreen) Title() string { return "Help" }
func (*appHelpScreen) Init() tea.Cmd { return nil }
func (h *appHelpScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		b := ModalBounds(m.Width, m.Height, lipgloss.NewStyle())
		h.modal.Width, h.modal.Height = b.Width, b.Height
	case tea.KeyMsg:
		if m.String() == "esc" || m.String() == "f1" || m.String() == "?" {
			return h, func() tea.Msg { return PopScreenMsg{} }
		}
		h.modal.Update(m)
	}
	return h, nil
}
func (h *appHelpScreen) View() string { return strings.TrimRight(h.modal.View(), "\n") }
