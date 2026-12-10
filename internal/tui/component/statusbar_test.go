package component

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestStatusBarPriorityAndBounds(t *testing.T) {
	s := StatusBar{Help: "enter:confirm  escape:cancel  x:extra", HelpKey: "F1:help", Width: 35, Loading: true, Confirm: true}
	v := s.View()
	if strings.Contains(v, "Loading") || !strings.Contains(v, "enter:confirm") || !strings.Contains(v, "F1:help") || strings.Contains(v, "x:extra") {
		t.Fatal(v)
	}
	for w := 1; w <= 80; w++ {
		s.Width = w
		v = s.View()
		if lipgloss.Width(v) > w || lipgloss.Height(v) > 2 {
			t.Fatalf("width %d: %q", w, v)
		}
	}
}

func TestStatusBarFlashReservesHelp(t *testing.T) {
	s := StatusBar{Flash: "a very long message", HelpKey: "F1:help", Width: 15}
	if v := s.View(); !strings.Contains(v, "F1:help") || lipgloss.Width(v) > 15 {
		t.Fatal(v)
	}
}

func TestStatusBar_FlashOverridesHelp(t *testing.T) {
	sb := StatusBar{
		Breadcrumbs: []string{"Home"},
		Help:        "q:quit",
		Flash:       "Copied: abc123",
		Width:       80,
	}

	view := sb.View()
	if !strings.Contains(view, "Copied: abc123") {
		t.Error("view should show flash message")
	}
}

func TestStatusBar_NoFlashShowsHelp(t *testing.T) {
	sb := StatusBar{
		Breadcrumbs: []string{"Home"},
		Help:        "q:quit",
		Width:       80,
	}

	view := sb.View()
	if !strings.Contains(view, "q:quit") {
		t.Error("view should show help when no flash")
	}
}

func TestStatusBar_LoadingOverridesHelp(t *testing.T) {
	sb := StatusBar{
		Breadcrumbs: []string{"Home"},
		Help:        "q:quit",
		Loading:     true,
		Width:       80,
	}

	view := sb.View()
	if !strings.Contains(view, "Loading...") {
		t.Error("view should show loading indicator")
	}
}

func TestStatusBar_FlashOverridesLoading(t *testing.T) {
	sb := StatusBar{
		Breadcrumbs: []string{"Home"},
		Help:        "q:quit",
		Flash:       "Done!",
		Loading:     true,
		Width:       80,
	}

	view := sb.View()
	if !strings.Contains(view, "Done!") {
		t.Error("flash should take priority over loading")
	}
	if strings.Contains(view, "Loading...") {
		t.Error("loading should not show when flash is active")
	}
}
