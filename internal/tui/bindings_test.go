package tui

import (
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

var _ help.KeyMap = BindingMap(nil)

func TestBindingMapProjectionAndDispatch(t *testing.T) {
	calls := 0
	enabled := false
	makeBinding := func(k, group string, priority int) binding.Binding {
		return binding.Binding{Key: key.NewBinding(key.WithKeys(k), key.WithHelp(k, k)), Group: group, Priority: priority, Handler: func() tea.Cmd { calls++; return nil }}
	}
	a, b, c := makeBinding("a", "screen", 1), makeBinding("b", "global", 3), makeBinding("c", "screen", 2)
	c.Enabled = func() bool { return enabled }
	m := BindingMap{a, b, c, {Key: key.NewBinding(key.WithKeys("z"))}}
	if got := m.ShortHelp(); len(got) != 2 || got[0].Help().Key != "b" || got[1].Help().Key != "a" {
		t.Fatalf("short help: %v", got)
	}
	if _, handled := m.Dispatch(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")}); handled || calls != 0 {
		t.Fatal("disabled binding dispatched")
	}
	enabled = true
	groups := m.FullHelp()
	if len(groups) != 2 || len(groups[0]) != 2 || groups[0][1].Help().Key != "c" || groups[1][0].Help().Key != "b" {
		t.Fatalf("full help: %v", groups)
	}
	_, handled := m.Dispatch(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if !handled || calls != 1 {
		t.Fatal("enabled binding was not dispatched")
	}
	c.Key.SetEnabled(false)
	if c.Active() {
		t.Fatal("disabled key binding active")
	}
}

func TestBindingMapDispatchFirstMatch(t *testing.T) {
	calls := 0
	b := binding.Binding{Key: key.NewBinding(key.WithKeys("x")), Handler: func() tea.Cmd { calls++; return nil }}
	_, handled := (BindingMap{b, b}).Dispatch(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if !handled || calls != 1 {
		t.Fatalf("handled=%v calls=%d", handled, calls)
	}
}
