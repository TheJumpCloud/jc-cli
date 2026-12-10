package cmd

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	tuifetch "github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

func TestR2AllowlistVsRegistry(t *testing.T) {
	s := session.New(session.Options{Profile: "p", Lookup: tuiCommandClass})
	ro := session.New(session.Options{Profile: "p", Role: "read_only", Lookup: tuiCommandClass})
	var allowed, hidden []string
	for _, e := range tui.BuildRegistry() {
		for _, v := range e.Schema.Verbs {
			if v != "create" && v != "update" && v != "delete" {
				continue
			}
			path := e.WritePath(v)
			name := e.Key + "/" + v
			class, ok := tuiCommandClass(strings.Join(path, " "))
			list := screen.NewListScreen(e)
			list.SetSession(s)
			detail := screen.NewDetailScreen(e, "id1", "test")
			detail.SetSession(s)
			detail.Update(tuifetch.DetailResultMsg{Data: []byte(`{"id":"id1"}`)})
			hint := ""
			switch v {
			case "create":
				hint = list.HelpKeys()
			case "update":
				hint = detail.HelpKeys()
			case "delete":
				hint = detail.HelpKeys()
			}
			marker := map[string]string{"create": "n:new", "update": "e:edit", "delete": "D:delete"}[v]
			available := ok && (class == "mutating" || class == "destructive")
			if strings.Contains(hint, marker) != available {
				t.Errorf("%s: hint %q, available=%v", name, hint, available)
			}
			if !available {
				hidden = append(hidden, fmt.Sprintf("%s (%s, %s)", name, strings.Join(path, " "), class))
				continue
			}
			a := session.NewAction(path, []string{"id1"}, []byte(`{"a":1}`))
			if err := s.Check(a); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if err := ro.Check(a); err == nil {
				t.Errorf("%s: read-only allowed", name)
			}
			allowed = append(allowed, name)
		}
	}
	sort.Strings(hidden)
	sort.Strings(allowed)
	t.Logf("authorizable %d: %v", len(allowed), allowed)
	t.Logf("hidden %d: %v", len(hidden), hidden)
}
