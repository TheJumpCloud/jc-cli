package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type overflowingScreen struct{ mockScreen }

func (s *overflowingScreen) View() string                        { return strings.Repeat("a\n", 100) }
func (s *overflowingScreen) Update(tea.Msg) (tea.Model, tea.Cmd) { return s, nil }
func (s *overflowingScreen) Busy() bool                          { return true }

func TestAppBoundsAndActivity(t *testing.T) {
	app := NewApp(&overflowingScreen{})
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := app.View()
	if lipgloss.Height(v) > 24 || !strings.Contains(v, "Loading...") {
		t.Fatal(v)
	}
}
