package tui

import (
	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"
)

func TestHeaderSessionIdentity(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	s := session.New(session.Options{Profile: "prod", OrgID: "org-id", Role: "read_only", Hosts: api.ResolvedHosts{Region: "eu"}})
	a := NewApp(&mockScreen{title: "Home"}, s)
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, item := range []string{"jc", "prod", "org-id", "eu", "READ-ONLY"} {
		if !strings.Contains(a.View(), item) {
			t.Errorf("missing %q from %q", item, a.View())
		}
	}
	a.Update(orgNameMsg{name: "Verified"})
	if !strings.Contains(a.View(), "Verified") {
		t.Fatal(a.View())
	}
}
