package screen

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func genericTestSession() *session.Session {
	return session.New(session.Options{Profile: "test", Lookup: func(string) (string, bool) { return "mutating", true }})
}

func TestDetailPromptVisibility(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		for _, tab := range []int{0, 1} {
			for _, prompt := range []string{"delete", "export"} {
				t.Run(fmt.Sprint(size, tab, prompt), func(t *testing.T) {
					d := NewDetailScreen(tui.ResourceEntry{Key: "users", DisplayName: "Users", Schema: schema.ResourceSchema{Verbs: []string{"delete"}}}, "id", "alice")
					d.SetSession(session.New(session.Options{Profile: "test", Lookup: func(string) (string, bool) { return "destructive", true }}))
					d.data = json.RawMessage(`{"name":"alice"}`)
					d.assocTargets = []string{"user_group"}
					d.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					// The prompts open from the Fields tab (D on Associations never deletes);
					// the tab is then forced to check that the prompt is visible on both.
					if prompt == "delete" {
						d.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
					} else {
						d.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
					}
					d.activeTab = tab
					view := d.View()
					want := "Export:"
					if prompt == "delete" {
						want = "Delete"
					}
					if !strings.Contains(view, want) {
						t.Fatalf("missing %s: %q", want, view)
					}
					for _, line := range strings.Split(view, "\n") {
						if strings.Contains(line, want) && strings.Contains(line, "alice  ") {
							t.Fatalf("prompt shares content line: %q", line)
						}
					}
					if len(strings.Split(strings.TrimSuffix(view, "\n"), "\n")) > size[1] {
						t.Fatalf("overflow: %q", view)
					}
				})
			}
		}
	}
}

func TestDetailDeleteRequiresSessionAndTypedName(t *testing.T) {
	d := NewDetailScreen(tui.ResourceEntry{Key: "users", Schema: schema.ResourceSchema{Verbs: []string{"delete"}}}, "id", "alice")
	d.data = json.RawMessage(`{}`)
	key := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	d.Update(key("D"))
	if d.confirming {
		t.Fatal("missing session allowed delete")
	}
	d.SetSession(session.New(session.Options{Profile: "test", Lookup: func(string) (string, bool) { return "destructive", true }}))
	d.Update(key("D"))
	d.Update(key("y"))
	if d.deleteTyped || !d.confirming {
		t.Fatal("naked y confirmed delete")
	}
	d.Update(tea.KeyMsg{Type: tea.KeyEsc})
	d.Update(key("d"))
	if d.confirming {
		t.Fatal("legacy d must only teach, never start a delete")
	}
	d.Update(key("D"))
	d.Update(key("alice"))
	d.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !d.deleteTyped {
		t.Fatal("matching name not accepted")
	}
}
