package component

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestHelpModalBoundsScrollAndEnabled(t *testing.T) {
	var bindings []key.Binding
	for i := 0; i < 30; i++ {
		bindings = append(bindings, key.NewBinding(key.WithKeys(fmt.Sprint(i)), key.WithHelp(fmt.Sprint(i), fmt.Sprintf("action %02d", i))))
	}
	disabled := key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "Create new resource"), key.WithDisabled())
	h := HelpModal{Width: 30, Height: 8, Groups: []HelpGroup{{Title: "Screen", Bindings: append(bindings, disabled)}, {Title: "Global", Bindings: []key.Binding{key.NewBinding(key.WithKeys("f1"), key.WithHelp("f1", "Help"))}}}}
	first := h.View()
	if lipgloss.Width(first) > h.Width || lipgloss.Height(first) > h.Height || !strings.Contains(first, "Screen") || strings.Contains(first, "Create new resource") {
		t.Fatalf("invalid first page: %q", first)
	}
	h.Update(tea.KeyMsg{Type: tea.KeyEnd})
	last := h.View()
	if !strings.Contains(last, "Global") || !strings.Contains(last, "f1") || strings.Contains(last, "action 00") {
		t.Fatalf("invalid last page: %q", last)
	}
	h.Update(tea.KeyMsg{Type: tea.KeyHome})
	if !strings.Contains(h.View(), "action 00") {
		t.Fatal("home did not scroll to start")
	}
}

func TestHelpModalTinyBounds(t *testing.T) {
	for w := 0; w < 10; w++ {
		for h := 0; h < 5; h++ {
			modal := HelpModal{Width: w, Height: h}
			view := modal.View()
			if lipgloss.Width(view) > w || (view != "" && lipgloss.Height(view) > h) {
				t.Fatalf("%dx%d: %q", w, h, view)
			}
		}
	}
}
