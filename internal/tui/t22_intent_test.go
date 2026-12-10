package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"testing"
)

type intentScreen struct {
	routingScreen
	result tea.Msg
}

func (s *intentScreen) Update(m tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := m.(tea.KeyMsg); ok {
		return s, func() tea.Msg { return s.result }
	}
	return s.routingScreen.Update(m)
}
func TestRoutingCoveredKeyIntentDropped(t *testing.T) {
	for _, msg := range []tea.Msg{PushScreenMsg{Screen: &routingScreen{name: "late"}}, FlashMsg{Text: "late"}} {
		root := &intentScreen{routingScreen: routingScreen{name: "root"}, result: msg}
		a := NewApp(root)
		cmd := routeUpdate(a, tea.KeyMsg{Type: tea.KeyEnter})
		routeUpdate(a, PushScreenMsg{Screen: &routingScreen{name: "cover"}})
		routeUpdate(a, cmd())
		if len(a.pending[root.scope]) != 0 || a.statusBar.Flash != "" {
			t.Fatal("covered key intent retained")
		}
		routeUpdate(a, PopScreenMsg{})
	}
}
func TestRoutingCoveredHelpIntentDropped(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	a.NewHelpScreen = func() Screen { return &routingScreen{name: "help"} }
	cmd := routeUpdate(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	routeUpdate(a, PushScreenMsg{Screen: &routingScreen{name: "cover"}})
	routeUpdate(a, cmd())
	if a.nav.Depth() != 2 || a.nav.Current().Title() != "cover" || a.nav.frames[1].help {
		t.Fatal("stale help intent changed active frame")
	}
}

func TestRoutingHelpUsesIdentityNotTitle(t *testing.T) {
	a := NewApp(&routingScreen{name: "Help"})
	a.NewHelpScreen = func() Screen { return &routingScreen{name: "Reference"} }
	routeDrain(a, routeUpdate(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}))
	if a.nav.Depth() != 2 {
		t.Fatal("screen named Help was mistaken for help")
	}
	routeDrain(a, routeUpdate(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}))
	if a.nav.Depth() != 1 {
		t.Fatal("help screen not toggled")
	}
}
