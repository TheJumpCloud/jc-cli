package screen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// t42Drain runs a screen's commands to completion and feeds the page replies back.
func t42Drain(l *ListScreen, cmd tea.Cmd) {
	l.ticking = true // no spinner: it would only sleep
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch m := c().(type) {
		case tea.BatchMsg:
			for _, sub := range m {
				run(sub)
			}
		case listPageMsg:
			_, next := l.Update(m)
			run(next)
		}
	}
	run(cmd)
}

func t42Custom(rows func(context.Context) ([]json.RawMessage, int, error)) tui.ResourceEntry {
	return tui.ResourceEntry{
		Key: "custom", DisplayName: "Custom", ClientType: tui.ClientV2,
		ListFunc: func(ctx context.Context, _ *api.V2Client) ([]json.RawMessage, int, error) { return rows(ctx) },
		Schema:   schema.ResourceSchema{IDField: "id", NameField: "name", DefaultFields: []string{"id", "name"}},
	}
}

func t42Rows(n int) []json.RawMessage {
	out := make([]json.RawMessage, n)
	for i := range out {
		out[i] = uxRaw(`{"id":"r%04d","name":"name %04d"}`, i, i)
	}
	return out
}

// A non-pageable source is adapted as a bounded complete result: it says it is
// complete, or capped, and a committed query matches locally.
func TestT42CustomListCompleteAndCapped(t *testing.T) {
	e := newUXEnv(t)
	for _, tc := range []struct {
		n                  int
		wantRows           int
		title, status, not string
	}{
		{3, 3, "Custom  3", "local match: every row is loaded", "capped"},
		{listCustomCap + 1000, listCustomCap, "first 5000 of 6000 (capped)", "local, partial: matches among the loaded rows only", ""},
	} {
		t.Run(fmt.Sprint(tc.n), func(t *testing.T) {
			l := NewListScreen(t42Custom(func(context.Context) ([]json.RawMessage, int, error) { return t42Rows(tc.n), tc.n, nil }))
			l.SetFetcher(e.Net.Fetcher())
			l.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			t42Drain(l, l.Init())
			if len(l.all) != tc.wantRows || l.pageable() || l.pg.more {
				t.Fatalf("%d loaded, more=%v", len(l.all), l.pg.more)
			}
			if tc.n <= listCustomCap && (!l.pg.complete || strings.Contains(l.View(), "more available")) {
				t.Fatalf("complete result not reported complete:\n%s", l.View())
			}
			l.filterBar.SetQuery("name 0002", nil)
			before := len(e.Log.Entries())
			t42Drain(l, tea.Batch(l.queryChanged()))
			v := l.View()
			if len(e.Log.Entries()) != before {
				t.Fatal("a local match must not touch the network")
			}
			if !strings.Contains(v, tc.title[:6]) || !strings.Contains(v, tc.status) || len(l.table.Rows) != 1 || strings.Contains(v, tc.not+"!") {
				t.Fatalf("custom list status (%d rows):\n%s", len(l.table.Rows), v)
			}
			l.filterBar.ClearFilters()
			t42Drain(l, l.queryChanged())
			if !strings.Contains(l.View(), tc.title) {
				t.Fatalf("title %q missing:\n%s", tc.title, l.View())
			}
		})
	}
}

func TestT42CustomListFlattenAndError(t *testing.T) {
	e := newUXEnv(t)
	ent := t42Custom(func(context.Context) ([]json.RawMessage, int, error) { return t42Rows(2), 2, nil })
	ent.FlattenFunc = func(rows []json.RawMessage) []json.RawMessage {
		return append(rows, uxRaw(`{"id":"extra","name":"extra"}`))
	}
	l := NewListScreen(ent)
	l.SetFetcher(e.Net.Fetcher())
	l.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	t42Drain(l, l.Init())
	if len(l.table.Rows) != 3 || !strings.Contains(l.View(), "extra") {
		t.Fatalf("FlattenFunc not applied:\n%s", l.View())
	}
	bad := NewListScreen(t42Custom(func(context.Context) ([]json.RawMessage, int, error) { return nil, 0, errors.New("boom\x1b[2J") }))
	bad.SetFetcher(e.Net.Fetcher())
	bad.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	t42Drain(bad, bad.Init())
	if v := bad.View(); !strings.Contains(v, "Request failed") || strings.Contains(v, "\x1b[2J") {
		t.Fatalf("error state:\n%s", v)
	}
}

func t42Entry(t *testing.T, key string) tui.ResourceEntry {
	if key == "gsuite" { // folded into the Cloud Directories sub-menu
		for _, c := range uxEntry(t, "cloud-directories").SubMenu {
			if c.Key == key {
				return c
			}
		}
	}
	return uxEntry(t, key)
}

func t42Empty(t *testing.T, key, path string, h uxHandler, sess *session.Session, picker bool) (*ListScreen, *uxDriver) {
	e := newUXEnv(t)
	e.Net.On("GET", path, h)
	l := NewListScreen(t42Entry(t, key))
	if picker {
		l.AsPicker(func(string, string) tea.Cmd { return nil })
	}
	return l, t42Mount(e, l, 100, 30, sess, true)
}

// A known integration's 404 is "not configured"; any other 404 is an error;
// an empty tenant and a filtered-empty result are different states again.
func TestT42EmptyStatesAreDistinct(t *testing.T) {
	_, d := t42Empty(t, "gsuite", "/api/v2/gsuites", uxStatus(http.StatusNotFound, `{"message":"nope"}`), t36WritableSession(), false)
	if v := d.View(); !strings.Contains(v, "Google Workspace is not configured") || strings.Contains(v, "No gsuite") {
		t.Fatalf("integration 404:\n%s", v)
	}
	_, d = t42Empty(t, "users", "/api/systemusers", uxStatus(http.StatusNotFound, `{"message":"nope"}`), t36WritableSession(), false)
	if v := d.View(); !strings.Contains(v, "Not found (HTTP 404)") || !strings.Contains(v, "not an empty result") || strings.Contains(v, "No users") {
		t.Fatalf("unexplained 404 must be an error:\n%s", v)
	}

	// Empty tenant: creating is offered only with the verb and the permission.
	empty := uxV1Results([]json.RawMessage{})
	_, d = t42Empty(t, "users", "/api/systemusers", empty, t36WritableSession(), false)
	if v := d.View(); !strings.Contains(v, "No users found.") || !strings.Contains(v, "n new") {
		t.Fatalf("empty tenant:\n%s", v)
	}
	_, d = t42Empty(t, "users", "/api/systemusers", empty, t26Session("read_only"), false)
	if v := d.View(); !strings.Contains(v, "No users found.") || strings.Contains(v, "n new") || strings.Contains(v, " n ") {
		t.Fatalf("read_only must not be offered create:\n%s", v)
	}
	_, d = t42Empty(t, "users", "/api/systemusers", empty, t36WritableSession(), true)
	if v := d.View(); strings.Contains(v, "n new") {
		t.Fatalf("a picker must not offer create:\n%s", v)
	}
	_, d = t42Empty(t, "policy-templates", "/api/v2/policytemplates", uxArray([]json.RawMessage{}), t36WritableSession(), false)
	if v := d.View(); !strings.Contains(v, "No policy templates found.") || strings.Contains(v, "n new") {
		t.Fatalf("no create verb:\n%s", v)
	}

	// Filtered-empty: not "no users", but "no users match".
	e := newUXEnv(t)
	b := newT42Backend(30)
	b.install(e)
	l := NewListScreen(uxEntry(t, "users"))
	d = t42Mount(e, l, 100, 30, t36WritableSession(), true)
	d.Key("/")
	d.Type("zzzz")
	if v := d.View(); !strings.Contains(v, "No users match `zzzz`") {
		t.Fatalf("preview with no match:\n%s", v)
	}
	d.Key("enter")
	d.Settle()
	v := d.View()
	if !strings.Contains(v, "No users match `~zzzz`") || !strings.Contains(v, "esc clear filter") || strings.Contains(v, "No users found") {
		t.Fatalf("committed filtered-empty:\n%s", v)
	}
}

// Tenant text is sanitized wherever the list prints it.
func TestT42ChipsAndTitleSanitized(t *testing.T) {
	l := NewListScreen(uxEntry(t, "users"))
	l.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	l.filterBar.SetQuery("a\x1b[2Jb", nil)
	l.destErr = "bad\x1b]0;pwn\x07"
	l.table.SortField = "user\x1bname"
	if v := l.View(); strings.ContainsRune(v, 0x1b) && strings.Contains(v, "[2J") || strings.Contains(v, "pwn\x07") {
		t.Fatalf("control sequence reached the screen: %q", v)
	}
}

// R3 N10: the displayed rows are recomputed on data and query changes, not per
// frame or per cursor move.
func TestT42NoRecomputeOnFrameOrCursor(t *testing.T) {
	_, _, l, d := t42Setup(t, 250, 100, 30)
	l.table.SortField = "username"
	l.rebuild(l.selectedKey(), 0) // local sort path is the expensive one
	n := l.rebuilds
	for i := 0; i < 50; i++ {
		_ = d.View()
		_ = l.View()
		_ = l.Bindings()
		l.HelpKeys()
	}
	d.Key("j", "j", "k", "down", "up")
	if l.rebuilds != n {
		t.Fatalf("rows recomputed %d times by frames and cursor moves", l.rebuilds-n)
	}
	d.Key("/")
	d.Type("u")
	if l.rebuilds == n {
		t.Fatal("a preview must recompute once per edit")
	}
}

// The list uses Table v2 specs: sortable columns come from the schema's sort fields.
func TestT42TableSpecs(t *testing.T) {
	l := NewListScreen(uxEntry(t, "users"))
	if len(l.table.Specs) != len(l.table.Columns) || len(l.table.Specs) == 0 {
		t.Fatalf("specs %d columns %d", len(l.table.Specs), len(l.table.Columns))
	}
	sortable := 0
	for _, c := range l.table.Specs {
		if c.Sort != 0 {
			sortable++
		}
	}
	if sortable == 0 {
		t.Fatal("no sortable column declared")
	}
	l.toggleAllFields()
	if len(l.table.Specs) != len(l.entry.Schema.Fields) {
		t.Fatal("all-fields did not rebuild the specs")
	}
}

// --- every advertised key reacts, in the states T-4.2 adds

func t42States() []t36State {
	mk := func(n int, fail bool, setup func(*uxDriver), width int) func(*uxEnv, int, int) (*uxDriver, tui.Screen) {
		b := newT42Backend(n)
		installed := map[*uxEnv]bool{}
		return func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			b.mu.Lock()
			b.reqs, b.failSkip = nil, map[int]int{}
			if fail {
				b.failSkip[100] = 1
			}
			b.mu.Unlock()
			if !installed[e] {
				installed[e] = true
				b.install(e)
			}
			if width > 0 {
				w = width
			}
			l := NewListScreen(uxEntry(e.t, "users"))
			d := t42Mount(e, l, w, h, t36WritableSession(), true)
			if setup != nil {
				setup(d)
			}
			return d, l
		}
	}
	return []t36State{
		{"t42 paged", 8, mk(250, false, nil, 0)},
		{"t42 page failed", 6, mk(250, true, func(d *uxDriver) { d.Key("G"); d.Settle() }, 0)},
		{"t42 preview typing", 2, mk(250, false, func(d *uxDriver) { d.Key("/"); d.Type("user00") }, 0)},
		{"t42 field completion", 3, mk(250, false, func(d *uxDriver) { d.Key("/"); d.Type("dep") }, 0)},
		{"t42 malformed", 2, mk(250, false, func(d *uxDriver) { d.Key("/"); d.Type("nosuch=1"); d.Key("enter") }, 0)},
		{"t42 chip, empty prompt", 3, mk(250, false, func(d *uxDriver) {
			d.Key("/")
			d.Type("department=Eng")
			d.Key("enter")
			d.Settle()
		}, 0)},
		{"t42 filtered", 8, mk(250, false, func(d *uxDriver) {
			d.Key("/")
			d.Type("department=Eng")
			d.Key("enter", "esc")
			d.Settle()
		}, 0)},
		{"t42 sorted", 8, mk(250, false, func(d *uxDriver) { d.Key("s"); d.Settle() }, 0)},
		{"t42 narrow, columns hidden", 8, mk(30, false, nil, 60)},
		{"t42 narrow, scrolled", 8, mk(30, false, func(d *uxDriver) { d.Key("l") }, 60)},
		{"t42 export, partial", 4, mk(250, false, func(d *uxDriver) { d.Key("ctrl+e") }, 0)},
		{"t42 first page in flight", 3, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			b := newT42Backend(250)
			b.install(e)
			l := NewListScreen(uxEntry(e.t, "users"))
			return t42Mount(e, l, w, h, t36WritableSession(), false), l
		}},
	}
}

func TestT42EveryAdvertisedKeyReacts(t *testing.T) {
	for _, st := range t42States() {
		t.Run(st.name, func(t *testing.T) {
			keys := t36PressAll(t, st, 80, 24)
			t.Logf("%s: pressed %v", st.name, keys)
		})
	}
}
