package tui

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

type t31Screen struct {
	mockScreen
	text, confirm, busy, dirty bool
	seen                       []string
	fired                      int
}

func (s *t31Screen) Update(m tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := m.(tea.KeyMsg); ok {
		s.seen = append(s.seen, k.String())
	}
	return s, nil
}
func (s *t31Screen) TextInputActive() bool { return s.text }
func (s *t31Screen) Confirming() bool      { return s.confirm }
func (s *t31Screen) Busy() bool            { return s.busy }
func (s *t31Screen) Dirty() bool           { return s.dirty }
func (s *t31Screen) Bindings() []binding.Binding {
	return []binding.Binding{{Key: key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "action")), Group: "Screen", Priority: 50, Enabled: func() bool { return !s.text && !s.confirm && !s.busy }, Handler: func() tea.Cmd { s.fired++; return nil }}}
}
func t31Key(s string) tea.KeyMsg {
	switch s {
	case "f1":
		return tea.KeyMsg{Type: tea.KeyF1}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "ctrl+o":
		return tea.KeyMsg{Type: tea.KeyCtrlO}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestT31BindingsStatesAndDispatch(t *testing.T) {
	for _, state := range []struct {
		name                string
		text, confirm, busy bool
	}{{"picker", false, false, false}, {"empty", false, false, false}, {"loading", false, false, true}, {"read_only", false, false, false}, {"form", true, false, false}, {"confirm", false, true, false}} {
		t.Run(state.name, func(t *testing.T) {
			s := &t31Screen{text: state.text, confirm: state.confirm, busy: state.busy}
			a := NewApp(s)
			a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			for _, b := range a.activeBindings() {
				if !b.Active() {
					continue
				}
				h := b.Key.Help()
				if h.Key == "" || h.Key == "F1" {
					continue
				}
				if h.Key == "q" {
					continue
				}
				if h.Key == "z" {
					a.Update(t31Key("z"))
					if s.fired != 1 {
						t.Fatal("advertised action did not fire")
					}
				}
			}
			if (state.text || state.confirm || state.busy) && strings.Contains(a.helpText(), "z:action") {
				t.Fatal(a.helpText())
			}
			a.Update(t31Key("?"))
			if state.text || state.confirm {
				if a.nav.Depth() != 1 || len(s.seen) == 0 || s.seen[len(s.seen)-1] != "?" {
					t.Fatal("? intercepted")
				}
			}
		})
	}
}
func TestT31HelpDraftAndBounds(t *testing.T) {
	s := &t31Screen{text: true}
	a := NewApp(s)
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cmd := routeUpdate(a, t31Key("f1"))
	routeDrain(a, cmd)
	if a.nav.Depth() != 2 || !strings.Contains(a.View(), "Keyboard Shortcuts") {
		t.Fatal(a.View())
	}
	if strings.Contains(a.footerView(), "q:quit") {
		t.Fatal(a.footerView())
	}
	routeDrain(a, routeUpdate(a, t31Key("esc")))
	if a.nav.Current() != s || !s.text {
		t.Fatal("draft/focus lost")
	}
}
func TestT31DirtyAndBusyBlockLeave(t *testing.T) {
	for _, which := range []string{"dirty", "busy"} {
		s := &t31Screen{}
		if which == "dirty" {
			s.dirty = true
		} else {
			s.busy = true
		}
		a := NewApp(&mockScreen{})
		a.Update(PushScreenMsg{Screen: s})
		cmd := routeUpdate(a, t31Key("ctrl+o"))
		if cmd != nil {
			routeUpdate(a, cmd())
		}
		if a.nav.Depth() != 2 || a.statusBar.Flash == "" {
			t.Fatalf("%s: left or no warning", which)
		}
	}
}
