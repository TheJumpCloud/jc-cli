package screen

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func TestRegistryPathHiddenAndBlocked(t *testing.T) {
	e := tui.ResourceEntry{Key: "unclassified", Schema: schema.ResourceSchema{Verbs: []string{"create", "update", "delete"}}}
	s := session.New(session.Options{Profile: "p", Lookup: func(string) (string, bool) { return "", false }})
	l := NewListScreen(e)
	l.SetSession(s)
	d := NewDetailScreen(e, "id", "name")
	d.SetSession(s)
	d.data = []byte(`{"id":"id"}`)
	for _, tc := range []struct {
		key    string
		hints  string
		update func(tea.Msg) (tea.Model, tea.Cmd)
	}{{"n", l.HelpKeys(), l.Update}, {"E", d.HelpKeys(), d.Update}, {"d", d.HelpKeys(), d.Update}} {
		if strings.Contains(tc.hints, tc.key+":") {
			t.Fatalf("%s advertised: %s", tc.key, tc.hints)
		}
		_, cmd := tc.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tc.key)})
		if cmd == nil {
			t.Fatalf("%s did not explain", tc.key)
		}
		msg, ok := cmd().(tui.FlashMsg)
		if !ok || !strings.Contains(msg.Text, "no authorizable CLI path") {
			t.Fatalf("%s: %#v", tc.key, msg)
		}
	}
}

func TestSessionEmptyProfileHidesHints(t *testing.T) {
	e := tui.ResourceEntry{Key: "users", Schema: schema.ResourceSchema{Verbs: []string{"create", "update", "delete"}}}
	s := session.New(session.Options{Lookup: func(string) (string, bool) { return "mutating", true }})
	l := NewListScreen(e)
	l.SetSession(s)
	d := NewDetailScreen(e, "id", "name")
	d.SetSession(s)
	d.data = []byte(`{}`)
	if l.HelpKeys() != "" || strings.Contains(d.HelpKeys(), "E:edit") || strings.Contains(d.HelpKeys(), "d:delete") {
		t.Fatal("write hints shown without profile")
	}
}
