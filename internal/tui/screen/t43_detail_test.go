package screen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var t43Now = time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

// t43Detail is a loaded detail on a fake clock, sized w x h.
func t43Detail(t *testing.T, key, id, name, data string, w, h int) *DetailScreen {
	t.Helper()
	d := NewDetailScreen(uxEntry(t, key), id, name)
	d.now = func() time.Time { return t43Now }
	d.applyDetail(json.RawMessage(data), t43Now.Add(-5*time.Minute))
	d.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return d
}

func t43Fits(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Errorf("view is %d lines, budget %d:\n%s", len(lines), h, v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("line is %d cells, budget %d: %q", lipgloss.Width(l), w, l)
		}
	}
}

func t43Key(d *DetailScreen, k string) tea.Cmd {
	var m tea.KeyMsg
	switch k {
	case "tab":
		m = tea.KeyMsg{Type: tea.KeyTab}
	case "enter":
		m = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		m = tea.KeyMsg{Type: tea.KeyEsc}
	case "ctrl+e":
		m = tea.KeyMsg{Type: tea.KeyCtrlE}
	default:
		m = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	_, c := d.Update(m)
	return c
}

const t43GroupData = `{"id":"g1","name":"Engineering","description":"All engineers","type":"user_group","email":"eng@example.com","attributes":{"posixGroups":[{"id":"1","name":"eng"}]}}`

func TestT43SectionLayouts(t *testing.T) {
	cases := []struct {
		name, key, id, data string
		want                []string // in order
		notWant             []string
	}{
		{"user", "users", "5f1b2c3d4e5f6a7b8c000003", string(uxUsers(3)[2]),
			[]string{"Identity", "username", "Status", "activated", "Security", "totp_enabled"}, []string{"Raw"}},
		{"device", "devices", "6a1b2c3d4e5f6a7b8c000001", strings.TrimSuffix(string(uxDevices(1)[0]), "}") + `,"extraField":"x"}`,
			[]string{"Identity", "displayName", "arch", "Status", "active", "lastContact", "Raw", "extraField"}, nil},
		{"group", "user-groups", "g1", t43GroupData,
			[]string{"Identity", "name", "Engineering", "Attributes", "attributes"}, []string{"Security"}},
		{"unknown schema", "users", "x1", `{"zeta":1,"alpha":"a","id":"x1","mid":{"a":[1,2]}}`, nil, nil},
	}
	for _, c := range cases {
		for _, sz := range [][2]int{{120, 40}, {80, 24}, {40, 16}} {
			t.Run(fmt.Sprint(c.name, sz), func(t *testing.T) {
				d := t43Detail(t, c.key, c.id, "obj", c.data, sz[0], sz[1])
				if c.name == "unknown schema" {
					d.entry.Key, d.entry.Schema = "mystery", schema.ResourceSchema{}
					d.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				}
				v := d.View()
				t43Fits(t, v, sz[0], sz[1])
				if sz[1] < 24 {
					return // narrow budgets scroll; content checks are for the roomy sizes
				}
				at := 0
				for _, w := range c.want {
					i := strings.Index(v[at:], w)
					if i < 0 {
						t.Fatalf("%q missing or out of order after offset %d:\n%s", w, at, v)
					}
					at += i
				}
				for _, w := range c.notWant {
					if strings.Contains(v, w) {
						t.Errorf("unexpected %q:\n%s", w, v)
					}
				}
				// The ID is in the header and nowhere else.
				if n := strings.Count(v, c.id); n != 1 {
					t.Errorf("ID %q appears %d times, want once:\n%s", c.id, n, v)
				}
			})
		}
	}
}

func TestT43UnknownSchemaOrdersDefaultFieldsFirst(t *testing.T) {
	d := t43Detail(t, "users", "id9", "n", `{"zeta":1,"alpha":2,"email":"a@b","username":"u"}`, 100, 30)
	d.entry.Key = "mystery" // no layout: the generic ordered fallback
	v := d.View()
	order := []string{"username", "email", "alpha", "zeta"} // schema default fields, then the rest sorted
	at := 0
	for _, k := range order {
		i := strings.Index(v[at:], k)
		if i < 0 {
			t.Fatalf("%q out of order:\n%s", k, v)
		}
		at += i
	}
	if strings.Contains(v, "Identity") {
		t.Errorf("fallback must not invent sections:\n%s", v)
	}
}

func TestT43CompactHeader(t *testing.T) {
	d := t43Detail(t, "users", "5f1b2c3d4e5f6a7b8c000003", "user03", string(uxUsers(3)[2]), 80, 24)
	lines := strings.Split(d.View(), "\n")
	if lines[0] != "user03 (user)" {
		t.Errorf("line 1 = %q", lines[0])
	}
	if want := "ID 5f1b2c3d4e5f6a7b8c000003  Status Active  updated 5m ago"; lines[1] != want {
		t.Errorf("line 2 = %q, want %q", lines[1], want)
	}
	// An object without a name says so and keeps its ID whole, wrapping at 40 cells.
	long := strings.Repeat("\u674e", 40) // 80 cells
	d = t43Detail(t, "users", long, "", `{"email":"x@y.z"}`, 40, 24)
	v := d.View()
	t43Fits(t, v, 40, 24)
	if !strings.HasPrefix(v, "(no name) (user)") {
		t.Errorf("unnamed header: %q", strings.SplitN(v, "\n", 2)[0])
	}
	if strings.Count(strings.ReplaceAll(v, "\n", ""), long) < 1 {
		t.Errorf("long ID must survive wrapping:\n%s", v)
	}
}

func TestT43TitleDirectJump(t *testing.T) {
	d := NewDetailScreen(uxEntry(t, "users"), "id1", "jdoe")
	if got := d.Title(); got != "jdoe" {
		t.Errorf("list-opened title = %q, want the bare name (the list is already on the trail)", got)
	}
	d.SetDirect()
	if got := d.Title(); got != "User: jdoe" {
		t.Errorf("direct title = %q, want the type in it", got)
	}
	g := NewDetailScreen(uxEntry(t, "user-groups"), "g1", "")
	g.SetDirect()
	if got := g.Title(); got != "User Group: g1" {
		t.Errorf("unnamed direct title = %q", got)
	}
}

func TestT43FalseIsNotMissing(t *testing.T) {
	d := t43Detail(t, "users", "u1", "u", `{"username":"u","suspended":false,"description":null,"company":""}`, 100, 40)
	v := d.View()
	for _, want := range []string{"suspended", "false", "description", "null", "company", "(empty)"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q missing:\n%s", want, v)
		}
	}
	if strings.Contains(v, "not returned") || strings.Contains(v, "totp_enabled") {
		t.Errorf("absent fields must not be invented by default:\n%s", v)
	}
	t43Key(d, "a")
	v = d.View()
	if !strings.Contains(v, "not returned") || !strings.Contains(v, "totp_enabled") {
		t.Errorf("all fields must show absent fields as not returned:\n%s", v)
	}
	if !strings.Contains(d.HelpKeys(), "a:fewer fields") {
		t.Errorf("a must say what it does next: %s", d.HelpKeys())
	}
}

func TestT43RelativeAndAbsoluteTime(t *testing.T) {
	for _, c := range []struct {
		ts, want string
	}{
		{"2025-01-02T03:04:00Z", "just now"},
		{"2025-01-02T02:59:05Z", "5m ago (2025-01-02 02:59:05 UTC)"},
		{"2025-01-01T03:04:05Z", "24h ago (2025-01-01 03:04:05 UTC)"},
		{"2024-12-20T03:04:05Z", "13d ago (2024-12-20 03:04:05 UTC)"},
		{"2024-06-02T03:04:05Z", "7mo ago (2024-06-02 03:04:05 UTC)"},
		{"2022-01-02T03:04:05Z", "3y ago (2022-01-02 03:04:05 UTC)"},
		{"2025-01-02T05:04:05Z", "in 2h (2025-01-02 05:04:05 UTC)"},
		{"2024-01-02T03:04:05.000+02:00", "1y ago (2024-01-02 01:04:05 UTC)"},
		{"2024-02-01T03:04:05Z", "11mo ago (2024-02-01 03:04:05 UTC)"},
	} {
		d := t43Detail(t, "users", "u1", "u", fmt.Sprintf(`{"username":"u","created":%q}`, c.ts), 100, 30)
		if v := d.View(); !strings.Contains(v, c.want) {
			t.Errorf("%s: want %q in:\n%s", c.ts, c.want, v)
		}
	}
	// Free text that merely looks dateish is not a timestamp.
	d := t43Detail(t, "users", "u1", "u", `{"username":"u","description":"2025-01-02"}`, 100, 30)
	if v := d.View(); !strings.Contains(v, "description  2025-01-02") {
		t.Errorf("date-only text must stay as written:\n%s", v)
	}
}

func TestT43RawHidesMaskedAndDuplicateIDs(t *testing.T) {
	data := `{"_id":"u1","username":"u","password":"hunter2","unknownThing":"visible","apiKey":"k-123456",` +
		`"mfa":{"secret":"topsecret","configured":true},"password_expired":false,"password_date":"2024-01-01T00:00:00Z"}`
	d := t43Detail(t, "users", "u1", "u", data, 100, 120)
	for _, all := range []bool{false, true} {
		d.allFields = all
		v := d.View()
		for _, leak := range []string{"hunter2", "topsecret", "k-123456"} {
			if strings.Contains(v, leak) {
				t.Fatalf("masked value %q leaked (all=%v):\n%s", leak, all, v)
			}
		}
		for _, want := range []string{"Raw", "unknownThing", "visible", "[hidden]", "configured", "password_expired", "false"} {
			if !strings.Contains(v, want) {
				t.Errorf("%q missing (all=%v):\n%s", want, all, v)
			}
		}
		if n := strings.Count(v, "u1"); n != 1 {
			t.Errorf("ID shown %d times (all=%v), want only in the header:\n%s", n, all, v)
		}
	}
}

func TestT43ScrolledLongUser(t *testing.T) {
	d := t43Detail(t, "users", uxLongUserID, "longuser", uxLongUser(), 80, 24)
	top := d.View()
	t43Fits(t, top, 80, 24)
	if !strings.Contains(top, "lines 1-") || !strings.Contains(top, "j/k: scroll") {
		t.Fatalf("overflow must show position and the scroll key:\n%s", top)
	}
	for i := 0; i < 8; i++ {
		t43Key(d, "j")
	}
	mid := d.View()
	t43Fits(t, mid, 80, 24)
	if mid == top || strings.Contains(mid, "lines 1-") {
		t.Fatalf("j did not scroll:\n%s", mid)
	}
	t43Key(d, "G")
	bottom := d.View()
	t43Fits(t, bottom, 80, 24)
	if m := regexp.MustCompile(`lines (\d+)-(\d+) of (\d+)`).FindStringSubmatch(bottom); m == nil || m[2] != m[3] {
		t.Fatalf("G did not reach the end:\n%s", bottom)
	}
	t43Key(d, "g")
	if d.View() != top {
		t.Errorf("g did not return to the top")
	}
	// Narrow terminal: the same content, still inside the budget at every scroll offset.
	d.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	for i := 0; i < 40; i++ {
		t43Fits(t, d.View(), 30, 10)
		t43Key(d, "j")
	}
}

// --- load, cache, stale, 404, read-only ---

// t43Load runs cmd (and any batches inside it) and delivers every result to d.
func t43Load(d *DetailScreen, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	m := cmd()
	if batch, ok := m.(tea.BatchMsg); ok {
		for _, c := range batch {
			t43Load(d, c)
		}
		return
	}
	d.Update(m)
}

func TestT43SharedCacheAndRefresh(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	f := e.Net.Fetcher()
	get := func() int {
		n := 0
		for _, l := range e.Log.Entries() {
			if l == "net GET /api/systemusers/"+t36UserID {
				n++
			}
		}
		return n
	}
	first := NewDetailScreen(uxEntry(t, "users"), t36UserID, "user01")
	first.SetFetcher(f)
	t43Load(first, first.Init())
	if first.data == nil || get() != 1 {
		t.Fatalf("first load: data=%v GETs=%d", first.data != nil, get())
	}
	// A second screen on the same session fetcher reads the shared cache: no request, data at once.
	second := NewDetailScreen(uxEntry(t, "users"), t36UserID, "user01")
	second.SetFetcher(f)
	cmd := second.Init()
	if second.data == nil || second.loading {
		t.Fatalf("a fresh cache hit must show data immediately (loading=%v)", second.loading)
	}
	t43Load(second, cmd)
	if get() != 1 || second.fetchedAt.IsZero() {
		t.Fatalf("fresh hit hit the network again (GETs=%d) or lost its age", get())
	}
	// r bypasses the cache and never blanks what is shown.
	cmd = second.refresh()
	if second.data == nil || !second.refreshing {
		t.Fatal("refresh blanked the data or did not mark itself refreshing")
	}
	t43Load(second, cmd)
	if get() != 2 || second.refreshing || second.staleErr != nil {
		t.Fatalf("refresh: GETs=%d refreshing=%v err=%v", get(), second.refreshing, second.staleErr)
	}
}

func TestT43StaleCacheShowsDataWhileRefreshFails(t *testing.T) {
	e := newUXEnv(t)
	e.Net.On("GET", "/api/systemusers/"+t36UserID, uxStatus(http.StatusInternalServerError, `{"message":"boom"}`))
	f := e.Net.Fetcher()
	// Seed an already-expired entry the way a real earlier load would have left it.
	key := fetch.PageKey{Kind: "detail", Resource: "users", Query: t36UserID}
	run, _ := f.LoadPage(context.Background(), key, fetch.NextGeneration(), time.Nanosecond, time.Second,
		func(context.Context) (fetch.PageResult, error) {
			return fetch.PageResult{Rows: []json.RawMessage{uxUsers(1)[0]}, Complete: true}, nil
		})
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	d := NewDetailScreen(uxEntry(t, "users"), t36UserID, "user01")
	d.SetFetcher(f)
	d.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	cmd := d.loadDetail(false)
	if d.data == nil || d.loading || !d.refreshing {
		t.Fatalf("stale hit must show data and revalidate: data=%v loading=%v refreshing=%v", d.data != nil, d.loading, d.refreshing)
	}
	if v := d.View(); !strings.Contains(v, "Showing cached data from") || !strings.Contains(v, "refreshing") || !strings.Contains(v, "username") {
		t.Fatalf("stale banner or data missing:\n%s", v)
	}
	t43Load(d, cmd)
	v := d.View()
	if d.staleErr == nil || !strings.Contains(v, "Refresh failed (HTTP 500)") || !strings.Contains(v, "username") {
		t.Fatalf("a failed refresh must keep the data and say so:\n%s", v)
	}
	if strings.Contains(v, "boom") {
		t.Errorf("server text must not reach the banner:\n%s", v)
	}
}

func TestT43NotFoundState(t *testing.T) {
	e := newUXEnv(t)
	e.Net.On("GET", "/api/systemusers/"+t36UserID, uxStatus(http.StatusNotFound, `{"message":"gone"}`))
	d, detail := t36DetailDriver(e, t36WritableSession(), 80, 24)
	v := d.View()
	for _, want := range []string{"Not found (HTTP 404)", "may have been deleted", "r retry", "esc back"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q missing:\n%s", want, v)
		}
	}
	if strings.Contains(v, "No details") || detail.data != nil {
		t.Errorf("a 404 is an error, not an empty record:\n%s", v)
	}
	if f := t26Foot(d); !strings.Contains(f, "r:retry") {
		t.Errorf("footer must offer retry: %q", f)
	}
	before := e.Log.Len()
	d.Key("r")
	d.Settle()
	if e.Log.Len() == before {
		t.Error("r did not retry")
	}
	if n := t26Writes(e); n != 0 {
		t.Errorf("wrote %d", n)
	}
}

// t36DetailDriver mounts a users detail for t36UserID under a real App.
func t36DetailDriver(e *uxEnv, sess *session.Session, w, h int) (*uxDriver, *DetailScreen) {
	detail := NewDetailScreen(tui.RegistryByKey()["users"], t36UserID, "user01")
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, sess)
	d.Send(tui.PushScreenMsg{Screen: detail})
	d.Settle()
	return d, detail
}

func TestT43ReadOnlyState(t *testing.T) {
	e := newUXEnv(t)
	d, detail := t36DetailDriver(e, t26Session("read_only"), 80, 24)
	if !strings.Contains(strings.Split(d.View(), "\n")[2], "read-only") {
		t.Errorf("header must say read-only:\n%s", d.View())
	}
	foot := t26Foot(d)
	for _, k := range []string{"D:", "e:edit"} {
		if strings.Contains(foot, k) {
			t.Errorf("read_only footer advertises %q: %s", k, foot)
		}
	}
	for _, k := range []string{"y:copy id", "ctrl+e:export", "b:pin"} {
		if !strings.Contains(foot, k) && !strings.Contains(detail.HelpKeys(), k) {
			t.Errorf("read_only must keep %q: %s", k, foot)
		}
	}
	d.Key("D")
	d.Settle()
	if detail.Confirming() || !strings.Contains(d.View(), "Write blocked") {
		t.Errorf("D must be refused with a reason:\n%s", d.View())
	}
	d.Key("e")
	d.Settle()
	if strings.Contains(d.View(), "Edit user") || strings.Contains(d.View(), "Update") {
		t.Errorf("e opened a form:\n%s", d.View())
	}
	if n := t26Writes(e); n != 0 {
		t.Errorf("read_only wrote %d", n)
	}
}

// --- bindings ---

func t43Keys(d *DetailScreen) map[string]string {
	out := map[string]string{}
	for _, b := range d.Bindings() {
		if h := b.Key.Help(); b.Active() && h.Key != "" && h.Desc != "" {
			out[h.Key] = h.Desc
		}
	}
	return out
}

func TestT43BindingsPerTab(t *testing.T) {
	d := t43Detail(t, "users", "u1", "u", `{"username":"u"}`, 80, 24)
	d.SetSession(genericTestSession())
	fields := t43Keys(d)
	for _, k := range []string{"a", "y", "Y", "ctrl+e", "D", "e", "b", "tab", "r"} {
		if fields[k] == "" {
			t.Errorf("Fields tab lacks %q: %v", k, fields)
		}
	}
	t43Key(d, "tab")
	assoc := t43Keys(d)
	if assoc["a"] != "" || assoc["D"] != "" {
		t.Errorf("Associations must not advertise a or D: %v", assoc)
	}
	for _, k := range []string{"y", "Y", "ctrl+e", "e", "b", "enter", "h/l", "tab", "r"} {
		if k == "enter" {
			continue // needs rows
		}
		if assoc[k] == "" {
			t.Errorf("Associations tab lacks %q: %v", k, assoc)
		}
	}
	// D there is inert, explains itself, and never deletes.
	cmd := t43Key(d, "D")
	if cmd == nil || d.Confirming() {
		t.Fatal("D on Associations must only explain")
	}
	if f, ok := cmd().(tui.FlashMsg); !ok || !strings.Contains(f.Text, "Remove link") {
		t.Errorf("no teach flash: %#v", cmd())
	}
	// a does nothing where it is not offered.
	before := d.allFields
	t43Key(d, "a")
	if d.allFields != before {
		t.Error("a toggled all-fields on the Associations tab")
	}
}

func TestT43AllFieldsOnlyOfferedWhenItRevealsSomething(t *testing.T) {
	// Every schema field is present and every field is classified: nothing to add.
	full := map[string]any{}
	for _, f := range schema.Resources["groups"].Fields {
		full[f.Name] = "v"
	}
	b, _ := json.Marshal(full)
	d := t43Detail(t, "user-groups", "x", "g", string(b), 80, 24)
	if t43Keys(d)["a"] != "" {
		t.Errorf("a offered although it reveals nothing: %v", t43Keys(d))
	}
	d = t43Detail(t, "user-groups", "x", "g", `{"name":"g"}`, 80, 24)
	if t43Keys(d)["a"] == "" {
		t.Errorf("a missing although fields were not returned")
	}
}

func TestT43EditOpensOnceAndNeverDuringDelete(t *testing.T) {
	pushes := func(cmd tea.Cmd) int {
		n := 0
		var walk func(tea.Cmd)
		walk = func(c tea.Cmd) {
			if c == nil {
				return
			}
			switch m := c().(type) {
			case tui.PushScreenMsg:
				n++
			case tea.BatchMsg:
				for _, x := range m {
					walk(x)
				}
			default:
				// tea.Sequence's message is an unexported []tea.Cmd.
				if v := reflect.ValueOf(m); v.Kind() == reflect.Slice {
					for i := 0; i < v.Len(); i++ {
						if x, ok := v.Index(i).Interface().(tea.Cmd); ok {
							walk(x)
						}
					}
				}
			}
		}
		walk(cmd)
		return n
	}
	d := t43Detail(t, "users", "u1", "u", `{"username":"u"}`, 80, 24)
	d.SetSession(genericTestSession())
	if n := pushes(t43Key(d, "e")); n != 1 {
		t.Errorf("e pushed %d forms, want 1", n)
	}
	if n := pushes(t43Key(d, "E")); n != 1 {
		t.Errorf("E pushed %d forms, want 1", n)
	}
	// R3 F2: with a delete in flight neither may stack a form over the screen.
	d.deleting = true
	for _, k := range []string{"e", "E"} {
		cmd := t43Key(d, k)
		if cmd == nil || pushes(cmd) != 0 {
			t.Fatalf("%s opened a form during a delete", k)
		}
		if f, ok := cmd().(tui.FlashMsg); !ok || !strings.Contains(f.Text, "Delete in progress") {
			t.Errorf("%s must explain: %#v", k, cmd())
		}
	}
	if t43Keys(d)["e"] != "" {
		t.Error("e still advertised during a delete")
	}
}

func TestT43Pin(t *testing.T) {
	var saved []config.Pin
	var savedScope config.PinScope
	var saveErr error
	uxSwap(t, &detailPinsLoad, func(config.PinScope) ([]config.Pin, error) { return append([]config.Pin(nil), saved...), nil })
	uxSwap(t, &detailPinsSave, func(s config.PinScope, p []config.Pin) error {
		if saveErr != nil {
			return saveErr
		}
		saved, savedScope = p, s
		return nil
	})
	d := t43Detail(t, "users", "u1", "jdoe", `{"username":"jdoe"}`, 80, 24)
	d.SetSession(session.New(session.Options{Profile: "prod", OrgID: "org1", Hosts: api.ResolvedHosts{Region: "eu"}}))
	flash := func() tui.FlashMsg {
		t.Helper()
		cmd := t43Key(d, "b")
		if cmd == nil {
			t.Fatal("b did nothing")
		}
		return cmd().(tui.FlashMsg)
	}
	if f := flash(); f.Text != "Pinned user jdoe" || f.Severity != component.Success {
		t.Errorf("flash = %+v", f)
	}
	if want := (config.PinScope{Profile: "prod", OrgID: "org1", Region: "eu"}); savedScope != want {
		t.Errorf("scope = %+v, want %+v", savedScope, want)
	}
	if len(saved) != 1 || saved[0].Kind != config.PinObject || saved[0].Resource != "users" || saved[0].ObjectID != "u1" || saved[0].Label != "jdoe" {
		t.Errorf("pin = %+v", saved)
	}
	if f := flash(); !strings.HasPrefix(f.Text, "Already pinned") || len(saved) != 1 {
		t.Errorf("second b: %+v, pins %d", f, len(saved))
	}
	saved = nil
	saveErr = errors.New("config is read-only")
	if f := flash(); f.Severity != component.Error || !strings.Contains(f.Text, "Pin failed: config is read-only") {
		t.Errorf("failed save must be an error flash: %+v", f)
	}
	// No region means no scope: refuse rather than pin into a guessed one.
	d.SetSession(session.New(session.Options{Profile: "prod"}))
	if f := flash(); f.Severity != component.Error || !strings.Contains(f.Text, "Pin failed") {
		t.Errorf("unscoped pin must fail: %+v", f)
	}
	d.SetSession(nil)
	if f := flash(); f.Severity != component.Error {
		t.Errorf("pin without a session must fail: %+v", f)
	}
}

// --- delete plan ---

func TestT43DeletePlanTypedNameThenYAndFeedback(t *testing.T) {
	e, d, detail := t36LoadedDetail(t, 80, 24)
	d.Key("D")
	v := d.View()
	for _, want := range []string{`Delete "user01" (user)`, "Target: " + t36UserID, "Org:", "destructive", "Type user01 then enter"} {
		if !strings.Contains(v, want) {
			t.Fatalf("plan lacks %q:\n%s", want, v)
		}
	}
	t43Fits(t, v, 80, 24)
	if !detail.typing() || !detail.TextInputActive() {
		t.Fatal("typing phase not reported")
	}
	d.Type("user01")
	d.Key("enter")
	if detail.typing() || detail.TextInputActive() || !strings.Contains(d.View(), "y: confirm") {
		t.Fatalf("armed phase wrong:\n%s", d.View())
	}
	// Editing after review must not redirect the write.
	d.Key("y")
	d.Settle()
	if n := t26Writes(e); n != 1 {
		t.Fatalf("writes = %d", n)
	}
	if v := d.View(); !strings.Contains(v, "Deleted user user01") {
		t.Fatalf("feedback must name the object:\n%s", v)
	}
}

func TestT43DeletePlanIsBoundToItsTarget(t *testing.T) {
	e, d, detail := t36LoadedDetail(t, 80, 24)
	d.Key("D")
	d.Type("user01")
	d.Key("enter")
	detail.id = "someone-else" // the screen now points elsewhere
	d.Key("y")
	d.Settle()
	if n := t26Writes(e); n != 0 {
		t.Fatalf("a re-pointed screen wrote %d", n)
	}
	if !strings.Contains(d.View(), "target changed after review") {
		t.Errorf("no explanation:\n%s", d.View())
	}
}

func TestT43ModalKeysAlwaysShowThePlanOrChooser(t *testing.T) {
	stray := []string{"x", "z", "1", "tab", "up", "down", "left", "right", "backspace", "?", "q", "H", "pgdown", "a", "b", "j", "D", "e", "d"}
	for _, size := range [][2]int{{80, 24}, {40, 12}, {120, 40}} {
		for _, mode := range []string{"delete", "export"} {
			t.Run(fmt.Sprint(mode, size), func(t *testing.T) {
				e, d, detail := t36LoadedDetail(t, size[0], size[1])
				marker := `Delete "user01"`
				open := func() {
					if mode == "delete" {
						d.Key("D")
					} else {
						d.Key("ctrl+e")
						marker = "Export:"
					}
				}
				open()
				for _, k := range stray {
					if !detail.Confirming() {
						open()
					}
					d.Key(k)
					if !detail.Confirming() {
						continue // the key closed the modal: nothing left to show
					}
					v := d.View()
					if !strings.Contains(v, marker) {
						t.Fatalf("%s modal consumed %q without its prompt visible:\n%s", mode, k, v)
					}
					t43Fits(t, v, size[0], size[1])
				}
				if n := t26Writes(e); n != 0 {
					t.Errorf("stray keys wrote %d", n)
				}
			})
		}
	}
}

// typing() follows the confirmation's phase, not its text.
func TestT43TypingFollowsConfirmPhase(t *testing.T) {
	d := t43Detail(t, "users", "u1", "alice", `{"username":"alice"}`, 80, 24)
	d.SetSession(t36WritableSession())
	d.beginDelete()
	if d.confirm.Phase() != component.PhaseTyping || !d.typing() {
		t.Fatal("not typing at the start")
	}
	for _, r := range "alice" {
		d.confirmKey(keyRune(r))
	}
	if !d.typing() {
		t.Fatal("typing must hold until enter")
	}
	d.confirmKey(tea.KeyMsg{Type: tea.KeyEnter})
	if d.typing() || !d.confirming || d.confirm.Phase() != component.PhaseArmed {
		t.Fatalf("matched name did not arm the plan:\n%s", d.View())
	}
}

// --- associations ---

func TestT43AssociationsNameFirstIDSecondAndMissingNames(t *testing.T) {
	d := t43Detail(t, "user-groups", "grp001", "Developers", `{"id":"grp001","name":"Developers"}`, 80, 24)
	t43Key(d, "tab")
	rows := []json.RawMessage{
		json.RawMessage(`{"type":"system","id":"aaa111bbb222ccc333ddd444"}`),
		json.RawMessage(`{"type":"system","id":"eee555fff666aaa777bbb888"}`),
		json.RawMessage(`{"type":"system","id":"ggg999"}`),
	}
	d.Update(fetch.AssociationsResultMsg{ResourceKey: "user-groups", TargetType: d.assocTargets[d.assocTargetIdx], Data: rows, Generation: d.assocGen})
	d.namesPending = true
	d.enrichAssocRows()
	if v := d.View(); !strings.Contains(v, "(resolving name)") {
		t.Fatalf("pending lookups must say so:\n%s", v)
	}
	d.Update(fetch.AssocNamesResolvedMsg{Names: map[string]string{"aaa111bbb222ccc333ddd444": "MacBook Pro"}, Generation: d.assocGen})
	v := d.View()
	t43Fits(t, v, 80, 24)
	if !strings.Contains(v, "(name unavailable)") {
		t.Errorf("a resolved-but-missing name must say so:\n%s", v)
	}
	var row string
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "MacBook Pro") {
			row = l
		}
	}
	if row == "" || strings.Index(row, "MacBook Pro") > strings.Index(row, "aaa111bbb222ccc333ddd444") {
		t.Errorf("name must come before the ID: %q", row)
	}
	header := ""
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "Name") && strings.Contains(l, "ID") {
			header = l
		}
	}
	if header == "" || strings.Index(header, "Name") > strings.Index(header, "Type") || strings.Index(header, "Type") > strings.Index(header, "ID") {
		t.Errorf("columns must run name, type, id: %q", header)
	}
	// Enter keeps drilling down, and passes the name along.
	cmd := t43Key(d, "enter")
	push, ok := cmd().(tui.PushScreenMsg)
	if !ok {
		t.Fatalf("enter did not push: %#v", cmd())
	}
	next := push.Screen.(*DetailScreen)
	if next.name != "MacBook Pro" || next.id != "aaa111bbb222ccc333ddd444" || !next.direct {
		t.Errorf("drill-down: name=%q id=%q direct=%v", next.name, next.id, next.direct)
	}
}

func TestT43AssociationsEmptyIsNotAMissingName(t *testing.T) {
	d := t43Detail(t, "users", "u1", "u", `{"username":"u"}`, 80, 24)
	t43Key(d, "tab")
	d.Update(fetch.AssociationsResultMsg{ResourceKey: "users", TargetType: d.assocTargets[0], Generation: d.assocGen})
	v := d.View()
	if !strings.Contains(v, "No associated user groups found") || strings.Contains(v, "name unavailable") {
		t.Errorf("an empty tab is an empty relationship:\n%s", v)
	}
	if !strings.Contains(v, "Associations (0)") && strings.Contains(v, "Associations (") {
		t.Errorf("partial counts must not appear:\n%s", v)
	}
}

func TestT43AssociationsMeasuredAtEverySize(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {40, 12}, {120, 50}, {24, 8}} {
		d := t43Detail(t, "users", "u1", "u", `{"username":"u"}`, sz[0], sz[1])
		t43Key(d, "tab")
		var rows []json.RawMessage
		for i := 0; i < 40; i++ {
			rows = append(rows, json.RawMessage(fmt.Sprintf(`{"type":"user_group","id":"5f1b2c3d4e5f6a7b8c%06x","name":"Group %d \u674e\u5c0f\u9f8d"}`, i, i)))
		}
		d.Update(fetch.AssociationsResultMsg{ResourceKey: "users", TargetType: d.assocTargets[0], Data: rows, Generation: d.assocGen})
		for i := 0; i < 45; i++ { // the cursor must stay inside the frame all the way down
			t43Fits(t, d.View(), sz[0], sz[1])
			t43Key(d, "j")
		}
		for i := 0; i < len(d.assocTargets); i++ { // and the selector stays bounded while cycling
			t43Key(d, "l")
			t43Fits(t, d.View(), sz[0], sz[1])
		}
	}
}

func TestT43AssociationsStatesAreComponents(t *testing.T) {
	d := t43Detail(t, "users", "u1", "u", `{"username":"u"}`, 80, 24)
	t43Key(d, "tab")
	if v := d.View(); !strings.Contains(v, "Loading user groups") {
		t.Errorf("loading state missing:\n%s", v)
	}
	d.Update(fetch.AssociationsResultMsg{ResourceKey: "users", TargetType: d.assocTargets[0], Generation: d.assocGen,
		Err: &api.APIError{StatusCode: 403}})
	v := d.View()
	if !strings.Contains(v, "Permission denied (HTTP 403)") || !strings.Contains(v, "r retry") {
		t.Errorf("assoc error state:\n%s", v)
	}
	t43Fits(t, v, 80, 24)
}

// --- sanitizing ---

const t43Attack = "a\x1b[31mb\x1b]0;pwn\x07c\u009b31md\u202ee\u2066f\x00g\rh\x1bPdcs\x1b\\i\u200ej"

func t43Dirty(s string) string {
	for _, r := range s {
		switch {
		case r == 0x1b, r == 0x07, r == '\r', r == 0:
			return fmt.Sprintf("control %U", r)
		case r >= 0x80 && r <= 0x9f:
			return fmt.Sprintf("C1 %U", r)
		case (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200e || r == 0x200f || r == 0x061c:
			return fmt.Sprintf("bidi %U", r)
		case r == utf8.RuneError:
			return "invalid utf8"
		}
	}
	return ""
}

func t43Clean(t *testing.T, what, v string) {
	t.Helper()
	if bad := t43Dirty(v); bad != "" {
		t.Errorf("%s leaks %s:\n%q", what, bad, v)
	}
}

func TestT43AttackStringsReachNoTerminal(t *testing.T) {
	style.SetASCII(true)
	t.Cleanup(func() { style.SetASCII(false) })
	for _, size := range [][2]int{{80, 24}, {40, 14}, {120, 40}} {
		w, h := size[0], size[1]
		obj := map[string]any{
			"_id": t43Attack, "username": t43Attack, t43Attack: t43Attack, "email": t43Attack,
			"description": t43Attack + "\n" + t43Attack, "nested": map[string]any{t43Attack: []any{t43Attack}},
			"created": t43Attack,
		}
		b, _ := json.Marshal(obj)
		d := t43Detail(t, "users", t43Attack, t43Attack, string(b), w, h)
		d.SetSession(t36WritableSession())
		t43Clean(t, "fields", d.View())
		t43Key(d, "a")
		t43Clean(t, "all fields", d.View())
		for i := 0; i < 20; i++ {
			t43Key(d, "j")
			t43Clean(t, "scrolled", d.View())
		}
		if got := d.Title(); t43Dirty(got) != "" {
			t.Errorf("Title leaks: %q", got)
		}
		d.SetDirect()
		if got := d.Title(); t43Dirty(got) != "" {
			t.Errorf("direct Title leaks: %q", got)
		}

		// Associations: attacker-controlled names and ids.
		t43Key(d, "tab")
		row := fmt.Sprintf(`{"type":"user_group","id":%q,"name":%q}`, t43Attack, t43Attack)
		d.Update(fetch.AssociationsResultMsg{ResourceKey: "users", TargetType: d.assocTargets[0], Generation: d.assocGen, Data: []json.RawMessage{json.RawMessage(row)}})
		t43Clean(t, "associations", d.View())
		d.Update(fetch.AssocNamesResolvedMsg{Names: map[string]string{t43Attack: t43Attack}, Generation: d.assocGen})
		t43Clean(t, "associations named", d.View())
		d.Update(fetch.AssociationsResultMsg{ResourceKey: "users", TargetType: d.assocTargets[0], Generation: d.assocGen, Err: errors.New(t43Attack)})
		t43Clean(t, "assoc error", d.View())
		t43Key(d, "tab")

		// The delete plan names the object: it must be as clean as the page.
		t43Key(d, "D")
		t43Clean(t, "delete plan", d.View())
		for _, r := range "abc" {
			d.confirmKey(keyRune(r))
		}
		t43Clean(t, "typed delete", d.View())
		d.dropConfirm()

		// Failed delete banner, stale banner, error and empty states.
		d.err = t43Attack
		t43Clean(t, "delete banner", d.View())
		d.err = ""
		d.staleErr = errors.New(t43Attack)
		t43Clean(t, "stale banner", d.View())

		failed := NewDetailScreen(uxEntry(t, "users"), t43Attack, t43Attack)
		failed.Update(tea.WindowSizeMsg{Width: w, Height: h})
		failed.loadErr = &api.APIError{StatusCode: 500, Message: t43Attack}
		t43Clean(t, "error state", failed.View())
		failed.loadErr = errors.New(t43Attack)
		t43Clean(t, "plain error state", failed.View())
		failed.loadErr = nil
		failed.loading = true
		t43Clean(t, "loading state", failed.View())

		// Flash text built from the object.
		for _, k := range []string{"b", "y"} {
			if cmd := t43Key(d, k); cmd != nil {
				if f, ok := cmd().(tui.FlashMsg); ok {
					t43Clean(t, "flash "+k, f.Text)
				}
			}
		}
	}
}

func TestT43EventDetailAttackStrings(t *testing.T) {
	style.SetASCII(true)
	t.Cleanup(func() { style.SetASCII(false) })
	ev := map[string]any{"event_type": t43Attack, "timestamp": t43Attack, t43Attack: t43Attack, "success": true,
		"nested": map[string]any{t43Attack: t43Attack}}
	b, _ := json.Marshal(ev)
	e := NewEventDetailScreen(b)
	e.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	t43Clean(t, "event view", e.View())
	t43Clean(t, "event title", e.Title())
	e.Update(ExplainResultMsg{Generation: e.explainGen, Explanation: t43Attack + "\n" + t43Attack})
	t43Clean(t, "explanation", e.View())
	e.Update(ExplainResultMsg{Generation: e.explainGen, Err: errors.New(t43Attack)})
	e.explaining, e.explainErr = false, safe(t43Attack)
	t43Clean(t, "explain error", e.View())
	e.explainErr = t43Attack // even if a future caller forgets to sanitize on the way in
	t43Clean(t, "explain error (raw)", e.View())
}

// --- the actions extension point ---

type t43Provider struct{ bs []binding.Binding }

func (p t43Provider) DetailBindings(DetailObject) []binding.Binding { return p.bs }

func TestT43ActionsProviderHook(t *testing.T) {
	d := t43Detail(t, "users", "u1", "u", `{"username":"u"}`, 80, 24)
	d.SetSession(genericTestSession())
	base := len(d.Bindings())
	uxSwap(t, &DetailActions, nil)
	if len(d.Bindings()) != base {
		t.Fatal("no provider must advertise nothing")
	}
	var got DetailObject
	calls := 0
	lock := adv(groupAct, 50, "L", "lock", []string{"L"}, func() tea.Cmd { calls++; return nil }, nil)
	clash := adv(groupAct, 99, "D", "hijack delete", []string{"D"}, func() tea.Cmd { calls += 100; return nil }, nil)
	uxSwap(t, &DetailActions, func(*session.Session) DetailActionProvider { return nil })
	if len(d.Bindings()) != base {
		t.Fatal("a nil provider must advertise nothing")
	}
	uxSwap(t, &DetailActions, func(*session.Session) DetailActionProvider {
		return providerFunc(func(o DetailObject) []binding.Binding { got = o; return []binding.Binding{lock, clash} })
	})
	keys := t43Keys(d)
	if keys["L"] != "lock" {
		t.Errorf("installed action not advertised: %v", keys)
	}
	if keys["D"] != "delete" {
		t.Errorf("a provider must not shadow a built-in key: %v", keys)
	}
	if got.ResourceKey != "users" || got.ID != "u1" || got.Name != "u" || got.Data == nil {
		t.Errorf("provider saw %+v", got)
	}
	t43Key(d, "L")
	if calls != 1 {
		t.Errorf("L ran %d times", calls)
	}
	// While a modal is open the provider's keys are not live.
	d.SetSession(t36WritableSession())
	t43Key(d, "D")
	if t43Keys(d)["L"] != "" {
		t.Error("provider action advertised inside the delete plan")
	}
}

type providerFunc func(DetailObject) []binding.Binding

func (f providerFunc) DetailBindings(o DetailObject) []binding.Binding { return f(o) }

// --- value helpers ---

func TestT43FormatDetailValueIsSanitized(t *testing.T) {
	for _, raw := range []string{
		fmt.Sprintf("%q", t43Attack),
		fmt.Sprintf(`{%q:%q}`, t43Attack, t43Attack),
		fmt.Sprintf(`[%q]`, t43Attack),
	} {
		got := formatDetailValue(json.RawMessage(raw))
		t43Clean(t, "formatDetailValue("+raw+")", got)
	}
	if got := formatDetailValue(nil); got != "null" {
		t.Errorf("missing value = %q", got)
	}
	if got := formatDetailValue(json.RawMessage(`false`)); got != "false" {
		t.Errorf("false = %q", got)
	}
}

func TestT43Singular(t *testing.T) {
	for in, want := range map[string]string{"Users": "User", "User Groups": "User Group", "Policies": "Policy", "Access": "Access", "": "x", "Classes": "Class"} {
		if got := singular(in, "x"); got != want {
			t.Errorf("singular(%q) = %q, want %q", in, got, want)
		}
	}
}
