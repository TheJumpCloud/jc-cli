package screen

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	tea "github.com/charmbracelet/bubbletea"
)

func TestHelpScreen_Title(t *testing.T) {
	h := NewHelpScreen()
	if h.Title() != "Help" {
		t.Errorf("Title = %q, want 'Help'", h.Title())
	}
}

func TestHelpScreen_EscPops(t *testing.T) {
	h := NewHelpScreen()

	_, cmd := h.Update(tea.KeyMsg{Type: tea.KeyEscape})
	if cmd == nil {
		t.Fatal("Esc should produce a command")
	}

	msg := cmd()
	if _, ok := msg.(tui.PopScreenMsg); !ok {
		t.Fatalf("expected PopScreenMsg, got %T", msg)
	}
}

func TestHelpScreen_QuestionMarkPops(t *testing.T) {
	h := NewHelpScreen()

	_, cmd := h.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if cmd == nil {
		t.Fatal("? should produce a command")
	}

	msg := cmd()
	if _, ok := msg.(tui.PopScreenMsg); !ok {
		t.Fatalf("expected PopScreenMsg, got %T", msg)
	}
}

func TestHelpScreen_ViewContent(t *testing.T) {
	h := NewHelpScreen()
	h.Update(tea.WindowSizeMsg{Width: 80, Height: 40})

	view := h.View()

	if !strings.Contains(view, "Keyboard Shortcuts") || !strings.Contains(view, "Esc: close") {
		t.Fatal("missing help title or dismiss hint")
	}
	if strings.Contains(view, "Create new resource") {
		t.Fatal("fallback must not advertise unavailable actions")
	}
}

func TestHelpScreen_IgnoresOtherKeys(t *testing.T) {
	h := NewHelpScreen()

	_, cmd := h.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if cmd != nil {
		t.Error("j key should not produce a command on help screen")
	}
}

func TestHelpScreen_F1Pops(t *testing.T) {
	_, cmd := NewHelpScreen().Update(tea.KeyMsg{Type: tea.KeyF1})
	if cmd == nil {
		t.Fatal("F1 should close the fallback help like ?")
	}
	if _, ok := cmd().(tui.PopScreenMsg); !ok {
		t.Fatalf("expected PopScreenMsg, got %T", cmd())
	}
}
