package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type confirmScreen struct {
	mockScreen
	on bool
}

func (c *confirmScreen) Confirming() bool { return c.on }

func (c *confirmScreen) Update(tea.Msg) (tea.Model, tea.Cmd) { return c, nil }

func (c *confirmScreen) HelpKeys() string { return "y:go" }

func TestAppConfirmingHidesLiveStatus(t *testing.T) {
	s := &confirmScreen{mockScreen: mockScreen{title: "Prompt"}, on: true}
	app := NewApp(&mockScreen{title: "Home"})
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	app.Update(PushScreenMsg{Screen: s})
	app.Update(FlashMsg{Text: "Copied: abc"})

	footer := func() string { v := app.View(); return v[strings.LastIndex(v, "\n")+1:] }
	if f := footer(); strings.Contains(f, "Copied") || !strings.Contains(f, "y:go") || !strings.Contains(f, "esc:cancel") {
		t.Fatalf("confirm footer must show prompt keys, not the toast: %q", f)
	}
	s.on = false
	if f := footer(); !strings.Contains(f, "Copied: abc") {
		t.Fatalf("toast should show once the prompt closes: %q", f)
	}
}
