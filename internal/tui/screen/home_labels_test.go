package screen

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
)

// Home shows no op counts: a read-only entry carries the text marker "ro", a
// sub-menu carries the focus glyph, and everything else carries nothing.
func TestHomeScreen_EntryMarkers(t *testing.T) {
	roSession := session.New(session.Options{Profile: "ops", Role: "read_only", Lookup: func(string) (string, bool) { return "destructive", true }})
	noLookup := session.New(session.Options{Profile: "ops"})
	list := func(context.Context, *api.V2Client) ([]json.RawMessage, int, error) { return nil, 0, nil }
	for _, tc := range []struct {
		name  string
		sess  *session.Session
		entry tui.ResourceEntry
		want  string
	}{
		{"writable", t36WritableSession(), tui.ResourceEntry{Key: "users", DisplayName: "Users", ListEndpoint: "/systemusers", Schema: schema.ResourceSchema{Verbs: []string{"list", "get", "create"}}}, "Users"},
		{"no session keeps capability only", nil, tui.ResourceEntry{Key: "users", DisplayName: "Users", ListEndpoint: "/systemusers", Schema: schema.ResourceSchema{Verbs: []string{"list", "get", "create"}}}, "Users"},
		{"read-only verbs", t36WritableSession(), tui.ResourceEntry{Key: "insights", DisplayName: "Insights", Schema: schema.ResourceSchema{Verbs: []string{"query", "count", "distinct"}}}, "Insights ro"},
		{"custom area", t36WritableSession(), tui.ResourceEntry{Key: "agents", DisplayName: "Agents", ListFunc: list, Schema: schema.ResourceSchema{Verbs: []string{"list", "get", "create"}}}, "Agents ro"},
		{"authoring", t36WritableSession(), tui.ResourceEntry{Key: "workflow-templates", DisplayName: "Workflow Templates", Authoring: true, Schema: schema.ResourceSchema{Verbs: []string{"list", "get"}}}, "Workflow Templates"},
		// GraphSourceType alone is not capability: it counts when the session can bind.
		{"associations, writable", t36WritableSession(), tui.ResourceEntry{Key: "software", DisplayName: "Software", ListEndpoint: "/x", GraphSourceType: "software_app", Schema: schema.ResourceSchema{Verbs: []string{"list", "get"}}}, "Software"},
		{"associations, no class for graph bind", noLookup, tui.ResourceEntry{Key: "software", DisplayName: "Software", ListEndpoint: "/x", GraphSourceType: "software_app", Schema: schema.ResourceSchema{Verbs: []string{"list", "get"}}}, "Software ro"},
		{"read_only role", roSession, tui.ResourceEntry{Key: "users", DisplayName: "Users", ListEndpoint: "/systemusers", Schema: schema.ResourceSchema{Verbs: []string{"list", "get", "create"}}}, "Users ro"},
		{"write verb with no CLI command", t36WritableSession(), tui.ResourceEntry{Key: "x", DisplayName: "Odd", ListEndpoint: "/x", Schema: schema.ResourceSchema{Verbs: []string{"list", "get"}}}, "Odd ro"},
		{"bespoke screen that writes", t36WritableSession(), tui.ResourceEntry{Key: "password-policies", DisplayName: "Password Policies"}, "Password Policies"},
		{"bespoke screen that reads", t36WritableSession(), tui.ResourceEntry{Key: "mfa-overview", DisplayName: "MFA Overview"}, "MFA Overview ro"},
		{"sub-menu", t36WritableSession(), tui.ResourceEntry{Key: "reports", DisplayName: "Reports", SubMenu: []tui.ResourceEntry{{Key: "a"}}}, "Reports " + style.Glyphs().Focus},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(strings.Fields(entryRow(tc.sess, tc.entry, false, 40)), " ")
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Every home entry labelled read-only must open screens that offer no
// write: no n on the list, no e or D on the detail, no associations tab.
func TestReadOnlyLabelMatchesTheScreens(t *testing.T) {
	var walk func([]tui.ResourceEntry)
	labelled := 0
	walk = func(es []tui.ResourceEntry) {
		for _, e := range es {
			if len(e.SubMenu) > 0 {
				walk(e.SubMenu)
				continue
			}
			if !e.ReadOnlyInTUI() || len(e.Schema.Verbs) == 0 {
				continue
			}
			labelled++
			l := NewListScreen(e)
			l.SetSession(t36WritableSession())
			d := NewDetailScreen(e, "x", "x")
			d.SetSession(t36WritableSession())
			d.data = json.RawMessage(`{"_id":"x"}`)
			keys := hints(l.Bindings()) + "  " + hints(d.Bindings())
			for _, w := range []string{"n:", "e:edit", "D:", "tab:"} {
				if strings.Contains(keys, w) {
					t.Errorf("%s is labelled read-only, but its screens offer %q (%s)", e.Key, w, keys)
				}
			}
		}
	}
	walk(tui.BuildRegistry())
	if labelled < 10 {
		t.Fatalf("only %d entries labelled read-only; the walk has gone blind", labelled)
	}
}

// The real list and detail footers, through the app. Keys come from Bindings:
// the screen's own actions by priority, then the shell's, F1 last. Legacy hint
// strings (HelpKeys of unmigrated screens) are no longer parsed into the footer.
func TestScreenFooters(t *testing.T) {
	users := tui.ResourceEntry{Key: "users", DisplayName: "Users", GraphSourceType: "user", Schema: schema.Resources["users"]}
	loadedList := func() tui.Screen {
		l := NewListScreen(users)
		l.table.Rows = uxUsers(2)
		return l
	}
	loadedDetail := func() tui.Screen {
		d := NewDetailScreen(users, "x", "x")
		d.data = json.RawMessage(`{"_id":"x"}`)
		return d
	}
	for _, tc := range []struct {
		name   string
		screen tui.Screen
		want   []string
		not    []string
	}{
		{"list", loadedList(), []string{"enter:open", "/:filter", "n:new", "s:sort", "y:copy id", "ctrl+e:export", "ctrl+o:back", "q:quit", "F1:help"}, []string{"c:copy", " e:export", "esc:back"}},
		{"detail", loadedDetail(), []string{"tab:associations", "e:edit", "D:delete", "y:copy id", "ctrl+e:export", "ctrl+o:back", "F1:help"}, []string{"E:edit", "d:delete", "c:copy", " e:export"}},
		// Not migrated yet: the legacy HelpKeys string is ignored, only shell keys show.
		{"recipes", NewRecipeListScreen(), []string{"ctrl+o:back", "H:home", "q:quit", "F1:help"}, []string{"n:new", "e:edit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := tui.NewApp(NewHomeScreen(nil), mdmTestSession())
			app.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
			app.Update(tui.PushScreenMsg{Screen: tc.screen})
			if l, ok := tc.screen.(*ListScreen); ok {
				l.loading = false // Init started a fetch that never completes here
			}
			got := app.View()
			foot := got[strings.LastIndex(got, "\n")+1:]
			for _, w := range tc.want {
				if !strings.Contains(foot, w) {
					t.Errorf("footer lacks %q: %s", w, foot)
				}
			}
			for _, w := range tc.not {
				if strings.Contains(" "+foot, w) {
					t.Errorf("footer has stale %q: %s", w, foot)
				}
			}
		})
	}
}
