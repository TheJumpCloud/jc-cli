package screen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func t47Pushed(t *testing.T, cmd tea.Cmd) tui.Screen {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	m, ok := cmd().(tui.PushScreenMsg)
	if !ok {
		t.Fatal("did not push a screen")
	}
	return m.Screen
}

// Every direct or pivot jump names the type in its trail entry; a detail opened
// from its own list keeps the bare name.
func TestT47DirectJumpsNameTheType(t *testing.T) {
	entries := tui.BuildRegistry()
	users := uxEntry(t, "users")

	obj := t47Pushed(t, ResolveDestination(entries, Destination{Destination: session.Destination{Resource: "users", ID: t36UserID}, Label: "alice"})).(*DetailScreen)
	if got := obj.Title(); got != "User: alice" {
		t.Errorf("destination object title %q", got)
	}

	pin := t47Pushed(t, NewDestinationResolver(entries).Open(PinDestination(config.ObjectPin(t46ScopeA, "users", t36UserID, "alice")))).(*DetailScreen)
	if !strings.HasPrefix(pin.Title(), "User: ") {
		t.Errorf("object pin title %q", pin.Title())
	}

	si := NewListScreen(uxEntry(t, "system-insights"))
	si.table.Rows = []json.RawMessage{json.RawMessage(`{"system_id":"` + t36UserID + `"}`)}
	piv := t47Pushed(t, si.openDetail()).(*DetailScreen)
	if !strings.Contains(piv.Title(), ": ") || !strings.HasPrefix(strings.ToLower(piv.Title()), "device") {
		t.Errorf("pivot title %q", piv.Title())
	}

	l := NewListScreen(users)
	l.table.Rows = []json.RawMessage{json.RawMessage(`{"_id":"` + t36UserID + `","username":"alice"}`)}
	from := t47Pushed(t, l.openDetail()).(*DetailScreen)
	if strings.Contains(from.Title(), ": ") {
		t.Errorf("a detail opened from its list should keep the bare name: %q", from.Title())
	}

	d := t43Detail(t, "user-groups", "grp001", "Developers", `{"id":"grp001","name":"Developers"}`, 80, 24)
	t43Key(d, "tab")
	d.Update(fetch.AssociationsResultMsg{ResourceKey: "user-groups", TargetType: d.assocTargets[d.assocTargetIdx], Data: []json.RawMessage{json.RawMessage(`{"type":"user","id":"` + t36UserID + `","name":"alice"}`)}, Generation: d.assocGen})
	assoc := t47Pushed(t, d.openAssocDetail()).(*DetailScreen)
	if !strings.HasPrefix(assoc.Title(), "User: ") {
		t.Errorf("association drill-down title %q", assoc.Title())
	}
}
