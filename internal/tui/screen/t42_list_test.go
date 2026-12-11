package screen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	tea "github.com/charmbracelet/bubbletea"
)

func TestT42PickerPrecedesPivot(t *testing.T) {
	entry := tui.ResourceEntry{PivotField: "system_id", PivotTargetKey: "devices", Schema: schema.ResourceSchema{IDField: "id", NameField: "name"}}
	var got string
	l := NewListScreen(entry).AsPicker(func(id, name string) tea.Cmd { got = id; return nil })
	l.table.Rows = []json.RawMessage{json.RawMessage(`{"id":"selected","system_id":"pivot"}`)}
	l.openDetail()
	if got != "selected" {
		t.Fatalf("picked %q", got)
	}
	for _, b := range l.Bindings() {
		if b.Key.Help().Key == "n" && (b.Enabled == nil || b.Enabled()) {
			t.Fatal("picker advertises create")
		}
	}
}

func TestT42ListErrorSanitized(t *testing.T) {
	l := NewListScreen(tui.ResourceEntry{})
	l.Update(fetch.ListResultMsg{Generation: l.generation, Err: errT42{}})
	if strings.Contains(l.View(), "\x1b") {
		t.Fatal("error contains terminal escape")
	}
}

type errT42 struct{}

func (errT42) Error() string { return "bad\x1b[2Jtext" }
