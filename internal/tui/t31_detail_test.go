package tui_test

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	tea "github.com/charmbracelet/bubbletea"
)

func TestT31OldDeleteNeverReachesDetail(t *testing.T) {
	detail := screen.NewDetailScreen(tui.RegistryByKey()["users"], "id", "Alice")
	a := tui.NewApp(&t31Home{})
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.Update(tui.PushScreenMsg{Screen: detail})
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if cmd != nil {
		a.Update(cmd()) // the teaching flash arrives as a command result
	}
	if detail.Confirming() || !strings.Contains(a.View(), "Delete moved to D") {
		t.Fatalf("old delete reached detail: %s", a.View())
	}
}

type t31Home struct{}

func (*t31Home) Init() tea.Cmd                         { return nil }
func (h *t31Home) Update(tea.Msg) (tea.Model, tea.Cmd) { return h, nil }
func (*t31Home) View() string                          { return "home" }
func (*t31Home) Title() string                         { return "Home" }
