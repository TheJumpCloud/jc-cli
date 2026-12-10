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

func (a *App) canLeave() bool {
	for _, frame := range a.nav.frames[1:] {
		if b, ok := frame.screen.(BusyScreen); ok && b.Busy() {
			return false
		}
		if s, ok := frame.screen.(DirtyScreen); ok && s.Dirty() {
			return false
		}
		// Legacy editors have no dirty contract; conservatively preserve drafts.
		if _, ok := frame.screen.(TextInputScreen); ok {
			name := reflect.Indirect(reflect.ValueOf(frame.screen)).Type().Name()
			if strings.Contains(name, "FormScreen") || strings.Contains(name, "AuthoringScreen") || strings.Contains(name, "EditorScreen") {
				return false
			}
		}
	}
	return !a.statusBar.Loading
}

func (a *App) leave(home bool) tea.Cmd {
	if !a.canLeave() {
		return func() tea.Msg {
			return FlashMsg{Text: "Finish work or save the draft before leaving", Severity: component.Warn}
		}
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
	a.InstallGlobal(binding.Binding{Key: key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")), Group: "Global", Priority: 10, Enabled: a.browsing, Handler: func() tea.Cmd { a.quitting = true; a.disposeAll(); return tea.Quit }})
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
		name := reflect.Indirect(reflect.ValueOf(a.nav.Current())).Type().Name()
		if name == "DetailScreen" && m.String() == "d" {
			return a.update(FlashMsg{Text: "Delete moved to D", Severity: component.Warn}, FrameScope{})
		}
		if name == "DetailScreen" && m.String() == "D" {
			return nil // Association state is private; never risk deleting the object.
		}
		if name == "HomeScreen" && m.String() == "d" {
			cmd, ok := BindingMap(a.globals).Dispatch(tea.KeyMsg{Type: tea.KeyF2})
			if !ok {
				return a.updateFrame(a.nav.Depth()-1, m)
			}
			return tea.Batch(a.update(FlashMsg{Text: "Dashboard moved to F2"}, FrameScope{}), scopeUpdateIntentCmd(a.currentScope(), cmd, true))
		}
		if name == "DashboardScreen" && (m.String() == "," || m.String() == "c") {
			cmd := a.updateFrame(a.nav.Depth()-1, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
			if m.String() == "c" {
				return tea.Batch(cmd, a.update(FlashMsg{Text: "Settings moved to ,"}, FrameScope{}))
			}
			return cmd
		}
		if name == "ListScreen" && m.String() == "e" {
			return nil // Legacy export must not claim the edit key.
		}
		if name == "ListScreen" || name == "DetailScreen" {
			if m.String() == "y" {
				m = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")}
			} else if m.String() == "c" {
				cmd := a.updateFrame(a.nav.Depth()-1, m)
				return tea.Batch(cmd, a.update(FlashMsg{Text: "Copy ID moved to y"}, FrameScope{}))
			}
			if m.String() == "ctrl+e" {
				return a.updateFrame(a.nav.Depth()-1, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
			}
		}
		if name == "DetailScreen" && m.String() == "e" {
			m = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("E")}
		} else if name == "DetailScreen" && m.String() == "E" {
			cmd := a.updateFrame(a.nav.Depth()-1, m)
			return tea.Batch(cmd, a.update(FlashMsg{Text: "Edit moved to e"}, FrameScope{}))
		}
		if name == "EventDetailScreen" && (m.String() == "y" || m.String() == "c") {
			old := m.String()
			cmd := a.updateFrame(a.nav.Depth()-1, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
			if old == "c" {
				return tea.Batch(cmd, a.update(FlashMsg{Text: "Copy JSON moved to y"}, FrameScope{}))
			}
			return cmd
		}
		if name == "EventDetailScreen" && m.String() == "e" {
			return nil
		}
		if name == "EventDetailScreen" && m.String() == "ctrl+e" {
			m = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")}
		}
	}
	if cmd, ok := a.screenBindings().Dispatch(m); ok {
		return scopeUpdateIntentCmd(a.currentScope(), cmd, true)
	}
	if _, migrated := a.nav.Current().(BindingProvider); !migrated && m.String() != "f1" && m.String() != "?" && m.String() != "ctrl+o" && m.String() != "H" && m.String() != "q" && m.String() != "f2" {
		return a.updateFrame(a.nav.Depth()-1, m)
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
