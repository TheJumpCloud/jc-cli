package tui

import (
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
	"testing"
)

type sizeSpy struct {
	mockScreen
	sizes []tea.WindowSizeMsg
}

func (s *sizeSpy) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m, ok := msg.(tea.WindowSizeMsg); ok {
		s.sizes = append(s.sizes, m)
	}
	return s, nil
}

// The chrome is a one-row header and a footer of a hint row plus, unless plain,
// a rule above it. The sizes are literals, not derived from the chrome helpers
// under test, so a change in chrome height fails here instead of agreeing with itself.
func TestResizeChromeNetOncePerChange(t *testing.T) {
	for _, tc := range []struct {
		mode               string
		plain              bool
		height24, height30 int
	}{
		{"bordered", false, 21, 27}, // 24 - 1 header - 2 footer; 30 - 1 - 2
		{"plain", true, 22, 28},     // 24 - 1 header - 1 footer (no rule)
	} {
		t.Run(tc.mode, func(t *testing.T) {
			style.SetPlain(tc.plain)
			t.Cleanup(func() { style.SetPlain(false) })
			home := &sizeSpy{mockScreen: mockScreen{title: "Home"}}
			app := NewApp(home)
			app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			if len(home.sizes) != 1 || home.sizes[0] != (tea.WindowSizeMsg{Width: 80, Height: tc.height24}) {
				t.Fatalf("home sizes %v want 80x%d", home.sizes, tc.height24)
			}
			app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			if len(home.sizes) != 1 {
				t.Fatalf("duplicate resize: %v", home.sizes)
			}
			child := &sizeSpy{mockScreen: mockScreen{title: "Users"}}
			app.Update(PushScreenMsg{Screen: child})
			if len(child.sizes) != 1 || child.sizes[0] != (tea.WindowSizeMsg{Width: 80, Height: tc.height24}) {
				t.Fatalf("push sizes %v", child.sizes)
			}
			next := &sizeSpy{mockScreen: mockScreen{title: "Other"}}
			app.Update(ReplaceScreenMsg{Screen: next})
			if len(next.sizes) != 1 || next.sizes[0] != (tea.WindowSizeMsg{Width: 80, Height: tc.height24}) {
				t.Fatalf("replace sizes %v", next.sizes)
			}
			app.Update(PopScreenMsg{})
			if len(home.sizes) != 2 || home.sizes[1] != (tea.WindowSizeMsg{Width: 80, Height: tc.height24}) {
				t.Fatalf("pop sizes %v", home.sizes)
			}
			app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			if len(home.sizes) != 3 || home.sizes[2] != (tea.WindowSizeMsg{Width: 100, Height: tc.height30}) {
				t.Fatalf("resize sizes %v want 100x%d", home.sizes, tc.height30)
			}
		})
	}
}
