package screen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
)

// The t36 "list empty" fixture answers {"results":null}: that is an empty
// tenant, not a shape error.
func TestT47ListEmptyIsARealEmptyState(t *testing.T) {
	for name, rows := range map[string][]json.RawMessage{"null": nil, "[]": {}} {
		t.Run(name, func(t *testing.T) {
			e := newUXEnv(t)
			e.Net.On("GET", "/api/systemusers", uxV1Results(rows))
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 100, 24, t36WritableSession())
			d.Send(tui.PushScreenMsg{Screen: NewListScreen(uxEntry(t, "users"))})
			d.Settle()
			v := d.View()
			if !strings.Contains(v, "No users found.") || strings.Contains(strings.ToLower(v), "error") || strings.Contains(v, "expected array") {
				t.Fatalf("not an empty state:\n%s", v)
			}
		})
	}
}
