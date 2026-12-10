package component

import (
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"strings"
	"testing"
)

func TestHeaderIdentityAndBounds(t *testing.T) {
	h := Header{Profile: "prod", OrgID: "org-id", Region: "eu", Role: "read_only", Breadcrumbs: []string{"Home", "Users", "jdoe"}, Width: 65}
	v := h.View()
	for _, want := range []string{"jc", "prod", "org-id", "eu", "READ-ONLY", "jdoe"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in %q", want, v)
		}
	}
	for w := 1; w <= 80; w++ {
		h.Width = w
		v = h.View()
		if lipgloss.Width(v) > w || lipgloss.Height(v) > 1 {
			t.Fatalf("width %d: %q", w, v)
		}
	}
	h = Header{Width: 80}
	if !strings.Contains(h.View(), "unknown") {
		t.Fatal(h.View())
	}
}

func TestHeaderSanitizesTerminalControls(t *testing.T) {
	h := Header{Profile: "\x1b[31mprod\x1b[0m\x07", Width: 80}
	if strings.ContainsAny(h.View(), "\x1b\x07") {
		t.Fatalf("unsafe header: %q", h.View())
	}
}

func TestHeaderShortensBreadcrumbFromLeft(t *testing.T) {
	h := Header{Profile: "p", OrgName: "o", Region: "eu", Breadcrumbs: []string{"Home", "Long category", "Users", "jdoe"}, Width: 35}
	v := h.View()
	want := "… › Users › jdoe"
	if style.Glyphs().Focus == ">" {
		want = "... > Users > jdoe"
	}
	if !strings.Contains(v, want) || strings.Contains(v, "Home") {
		t.Fatal(v)
	}
}
