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
func TestResizeChromeNetOncePerChange(t *testing.T) {
	home := &sizeSpy{mockScreen: mockScreen{title: "Home"}}
	app := NewApp(home)
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	want := 21 // one header row and a two-row footer
	if style.Plain() {
		want = 22
	}
	if len(home.sizes) != 1 || home.sizes[0] != (tea.WindowSizeMsg{Width: 80, Height: want}) {
		t.Fatalf("home sizes %v want 80x%d", home.sizes, want)
	}
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if len(home.sizes) != 1 {
		t.Fatalf("duplicate resize: %v", home.sizes)
	}
	child := &sizeSpy{mockScreen: mockScreen{title: "Users"}}
	app.Update(PushScreenMsg{Screen: child})
	if len(child.sizes) != 1 || child.sizes[0].Height != want {
		t.Fatalf("push sizes %v", child.sizes)
	}
	next := &sizeSpy{mockScreen: mockScreen{title: "Other"}}
	app.Update(ReplaceScreenMsg{Screen: next})
	if len(next.sizes) != 1 || next.sizes[0].Height != want {
		t.Fatalf("replace sizes %v", next.sizes)
	}
	app.Update(PopScreenMsg{})
	if len(home.sizes) != 2 || home.sizes[1].Height != want {
		t.Fatalf("pop sizes %v", home.sizes)
	}
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if len(home.sizes) != 3 {
		t.Fatalf("resize sizes %v", home.sizes)
	}
}
