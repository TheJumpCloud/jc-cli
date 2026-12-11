package screen

import (
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/spf13/viper"
)

var (
	t46ScopeA = config.PinScope{Profile: "prod", OrgID: "org-a", Region: "us"}
	t46ScopeB = config.PinScope{Profile: "prod", OrgID: "org-b", Region: "us"}
)

// t46Session is a writable session for scope, as `jc tui` builds one.
func t46Session(s config.PinScope) *session.Session {
	return session.New(session.Options{Profile: s.Profile, OrgID: s.OrgID, Hosts: api.ResolvedHosts{Region: s.Region},
		Lookup: func(string) (string, bool) { return "destructive", true }})
}

// t46RealConfig points the config layer at a temp file (optionally pre-filled)
// and restores the real pin and bookmark storage, which newUXEnv fakes.
func t46RealConfig(t *testing.T, e *uxEnv, content string) string {
	t.Helper()
	path := e.Dir + "/jc/config.yaml"
	t.Setenv("JC_CONFIG", path)
	if err := os.MkdirAll(e.Dir+"/jc", 0o700); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t46Restart(t)
	uxSwap(t, &bookmarkLoader, func() []string { return config.TUIBookmarks() })
	uxSwap(t, &bookmarkSaver, func(keys []string) error { return config.SetTUIBookmarks(keys) })
	return path
}

// t46Restart is a new process over the same file.
func t46Restart(t *testing.T) {
	t.Helper()
	viper.Reset()
	if err := config.Init(); err != nil {
		t.Fatalf("config.Init: %v", err)
	}
}

func t46Savepins(t *testing.T, scope config.PinScope, pins ...config.Pin) {
	t.Helper()
	if err := config.SavePins(scope, pins); err != nil {
		t.Fatalf("SavePins: %v", err)
	}
}

func t46PinIDs(pins []config.Pin) []string {
	var out []string
	for _, p := range pins {
		out = append(out, p.ID)
	}
	return out
}

// t46Capture records the query of every users list request.
type t46Capture struct {
	mu      sync.Mutex
	queries []map[string][]string
}

func (c *t46Capture) handler(inner uxHandler) uxHandler {
	return func(r *http.Request, body []byte) (int, string) {
		c.mu.Lock()
		c.queries = append(c.queries, r.URL.Query())
		c.mu.Unlock()
		return inner(r, body)
	}
}

func (c *t46Capture) last() map[string][]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queries) == 0 {
		return nil
	}
	return c.queries[len(c.queries)-1]
}

// Legacy bookmarks and new typed pins each reopen the right resource, query
// or object, through the real config, the real resolver and a real App.
func TestT46PinsReopenTheRightDestination(t *testing.T) {
	e := newUXEnv(t)
	cap := &t46Capture{}
	e.Net.On("GET", "/api/systemusers", cap.handler(uxV1Results(uxUsers(3))))
	t46RealConfig(t, e, "tui:\n  bookmarks: [users, devices]\n")

	open := func(h *HomeScreen, i int) tui.Screen {
		t.Helper()
		msg, ok := h.resolver.Open(PinDestination(h.pins[i]))().(tui.PushScreenMsg)
		if !ok {
			t.Fatalf("pin %d did not push a screen", i)
		}
		return msg.Screen
	}

	// Legacy: tui.bookmarks migrates in memory and opens the matching lists.
	h := NewHomeScreen(tui.BuildRegistry())
	h.SetSession(t46Session(t46ScopeA))
	if got, want := t46PinIDs(h.pins), []string{"resource:users", "resource:devices"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy pins = %v, want %v", got, want)
	}
	for i, key := range []string{"users", "devices"} {
		if l, ok := open(h, i).(*ListScreen); !ok || l.entry.Key != key {
			t.Errorf("legacy pin %d opens %T, want the %s list", i, open(h, i), key)
		}
	}

	// New: object and query pins, mixed with resource pins, order kept.
	t46Savepins(t, t46ScopeA,
		config.ResourcePin("users"),
		config.ObjectPin(t46ScopeA, "users", t36UserID, "user01"),
		config.QueryPin(t46ScopeA, "users", "Engineers", "", []config.PinFilter{{Field: "department", Op: "eq", Value: "Engineering"}}, "-username"),
		config.ResourcePin("devices"),
		// A value holding = < > ! must reach the filter exactly as stored.
		config.QueryPin(t46ScopeA, "users", "Odd", "", []config.PinFilter{{Field: "department", Op: "eq", Value: "a=b<c>!d"}}, ""))
	t46Restart(t)
	h = NewHomeScreen(tui.BuildRegistry())
	h.SetSession(t46Session(t46ScopeA))
	if len(h.pins) != 5 || h.pins[1].Kind != config.PinObject || h.pins[2].Kind != config.PinQuery {
		t.Fatalf("pins = %v, want resource, object, query, resource in that order", t46PinIDs(h.pins))
	}

	d := t36Mount(e, h, 120, 30, t46Session(t46ScopeA))
	if v := d.View(); !strings.Contains(v, "Pinned") || !strings.Contains(v, "user01") || !strings.Contains(v, "Engineers") {
		t.Fatalf("Pinned row lacks the pins:\n%s", v)
	}

	obj, ok := open(h, 1).(*DetailScreen)
	if !ok || obj.id != t36UserID || obj.entry.Key != "users" {
		t.Fatalf("object pin opens %T %+v", open(h, 1), obj)
	}
	q, ok := open(h, 2).(*ListScreen)
	if !ok || q.entry.Key != "users" || len(q.filterBar.Filters()) != 1 || q.filterBar.Filters()[0].Field != "department" ||
		q.filterBar.Filters()[0].Operator != "eq" || q.filterBar.Filters()[0].Value != "Engineering" || q.table.SortField != "username" || !q.table.SortDesc {
		t.Fatalf("query pin opens %T with %v sort %q", open(h, 2), q.filterBar.Filters(), q.table.SortField)
	}

	odd, ok := open(h, 4).(*ListScreen)
	if !ok || odd.destErr != "" || len(odd.filterBar.Filters()) != 1 || odd.filterBar.Filters()[0].Value != "a=b<c>!d" ||
		odd.filterBar.Filters()[0].Operator != "eq" || odd.filterBar.Filters()[0].Field != "department" {
		t.Fatalf("pin with = < > ! opens %T err=%q filters=%v", open(h, 4), odd.destErr, odd.filterBar.Filters())
	}

	// Through the keyboard: the object pin reads its object, the query pin's
	// first fetch already carries the filter and the sort.
	d.Key("up", "l", "enter")
	d.Settle()
	if !uxLogHas(e, "net GET /api/systemusers/"+t36UserID) {
		t.Errorf("object pin did not fetch its object: %v", e.Log.Entries())
	}
	d = t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 120, 30, t46Session(t46ScopeA))
	d.Key("up", "l", "l", "enter")
	d.Settle()
	got := cap.last()
	if got == nil || !strings.Contains(strings.Join(got["filter"], " "), "department:$eq:Engineering") || strings.Join(got["sort"], "") != "-username" {
		t.Errorf("query pin's first fetch = %v, want filter and sort applied", got)
	}
}

func uxLogHas(e *uxEnv, entry string) bool {
	for _, l := range e.Log.Entries() {
		if l == entry {
			return true
		}
	}
	return false
}

// Another org's pins are never shown, even if the store hands them over.
func TestT46NoCrossOrgPins(t *testing.T) {
	e := newUXEnv(t)
	t46RealConfig(t, e, "")
	t46Savepins(t, t46ScopeA, config.ResourcePin("users"), config.ObjectPin(t46ScopeA, "users", "aaa111", "alice-in-org-a"))
	t46Savepins(t, t46ScopeB, config.ResourcePin("users"), config.ObjectPin(t46ScopeB, "users", "bbb222", "bob-in-org-b"),
		config.QueryPin(t46ScopeB, "devices", "B Macs", "mac", nil, ""))
	t46Restart(t)

	mount := func(s *session.Session) (*HomeScreen, string) {
		h := NewHomeScreen(tui.BuildRegistry())
		d := t36Mount(e, h, 120, 30, s)
		return h, d.View()
	}
	h, v := mount(t46Session(t46ScopeA))
	if !strings.Contains(v, "alice-in-org-a") || strings.Contains(v, "bob-in-org-b") || strings.Contains(v, "B Macs") || len(h.pins) != 2 {
		t.Errorf("org A sees %v:\n%s", t46PinIDs(h.pins), v)
	}
	h, v = mount(t46Session(t46ScopeB))
	if !strings.Contains(v, "bob-in-org-b") || strings.Contains(v, "alice-in-org-a") || len(h.pins) != 3 {
		t.Errorf("org B sees %v:\n%s", t46PinIDs(h.pins), v)
	}
	// No profile or region: nothing scoped is visible, only global resource pins.
	h, v = mount(session.New(session.Options{Profile: "prod"}))
	if strings.Contains(v, "alice-in-org-a") || strings.Contains(v, "bob-in-org-b") || len(h.pins) != 1 {
		t.Errorf("an unscoped session sees %v:\n%s", t46PinIDs(h.pins), v)
	}
	// A loader that hands over foreign pins anyway is filtered.
	uxSwap(t, &pinLoader, func(config.PinScope) ([]config.Pin, error) {
		return []config.Pin{config.ObjectPin(t46ScopeB, "users", "bbb222", "leak"), config.ResourcePin("users")}, nil
	})
	h, v = mount(t46Session(t46ScopeA))
	if strings.Contains(v, "leak") || len(h.pins) != 1 {
		t.Errorf("foreign pin shown: %v", t46PinIDs(h.pins))
	}
	// Saving from org A keeps org B's pins in the file.
	h, _ = mount(t46Session(t46ScopeA))
	h.pinCur, h.onPins = 0, true
	uxSwap(t, &pinLoader, func(s config.PinScope) ([]config.Pin, error) { return config.LoadPins(s) })
	h.loadPins()
	h.movePin(1)
	if all, _ := config.LoadPins(t46ScopeB); len(all) != 3 {
		t.Errorf("org B lost pins after org A reordered: %v", t46PinIDs(all))
	}
}

// A failed save reverts: the screen shows what is stored, and says so.
func TestT46PinSaveFailureRevertsAndFlashes(t *testing.T) {
	setup := func(t *testing.T) (*uxEnv, *HomeScreen, *uxDriver) {
		e := newUXEnv(t)
		t46RealConfig(t, e, "")
		t46Savepins(t, t46ScopeA, config.ResourcePin("users"), config.ObjectPin(t46ScopeA, "users", "aaa111", "alice"), config.ResourcePin("devices"))
		t46Restart(t)
		h := NewHomeScreen(tui.BuildRegistry())
		d := t36Mount(e, h, 120, 30, t46Session(t46ScopeA))
		d.Key("up") // into the Pinned row
		return e, h, d
	}
	flashed := func(d *uxDriver) bool {
		d.Settle()
		return strings.Contains(d.View(), "Could not save pins")
	}

	t.Run("move", func(t *testing.T) {
		_, h, d := setup(t)
		uxSwap(t, &pinSaver, func(config.PinScope, []config.Pin) error { return errors.New("disk full\x1b[31m") })
		want := t46PinIDs(h.pins)
		d.Key("]")
		if !flashed(d) || !reflect.DeepEqual(t46PinIDs(h.pins), want) || h.pinCur != 0 {
			t.Fatalf("move: order %v cursor %d\n%s", t46PinIDs(h.pins), h.pinCur, d.View())
		}
		if strings.Contains(d.View(), "\x1b[31m") {
			t.Error("error text must be sanitized")
		}
	})
	t.Run("unpin object", func(t *testing.T) {
		_, h, d := setup(t)
		uxSwap(t, &pinSaver, func(config.PinScope, []config.Pin) error { return errors.New("disk full") })
		d.Key("l", "b")
		if !flashed(d) || len(h.pins) != 3 || !strings.Contains(d.View(), "alice") {
			t.Fatalf("unpin: %v\n%s", t46PinIDs(h.pins), d.View())
		}
	})
	t.Run("pin a list", func(t *testing.T) {
		_, h, d := setup(t)
		uxSwap(t, &bookmarkSaver, func([]string) error { return errors.New("disk full") })
		d.Key("down", "down", "b") // back in the grid, on an unpinned entry
		if !flashed(d) || len(h.pins) != 3 {
			t.Fatalf("pin: %v\n%s", t46PinIDs(h.pins), d.View())
		}
	})
	t.Run("read-only config file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores file modes")
		}
		e, h, d := setup(t)
		path := e.Dir + "/jc/config.yaml"
		before, _ := os.ReadFile(path)
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(path, 0o600)
		d.Key("]")
		after, _ := os.ReadFile(path)
		if !flashed(d) || string(before) != string(after) || h.pinCur != 0 || h.pins[0].ID != "resource:users" {
			t.Fatalf("real failure: order %v, file changed=%v\n%s", t46PinIDs(h.pins), string(before) != string(after), d.View())
		}
	})
}

// Move and unpin are real bindings, advertised only on a pin, and persist.
func TestT46MoveAndUnpinPersist(t *testing.T) {
	e := newUXEnv(t)
	t46RealConfig(t, e, "")
	t46Savepins(t, t46ScopeA, config.ResourcePin("devices"), config.ObjectPin(t46ScopeA, "users", "aaa111", "alice"),
		config.QueryPin(t46ScopeA, "devices", "Macs", "mac", nil, ""), config.ResourcePin("users"))
	t46Restart(t)
	h := NewHomeScreen(tui.BuildRegistry())
	d := t36Mount(e, h, 120, 30, t46Session(t46ScopeA))

	adv := func() string { return hints(h.Bindings()) }
	if strings.Contains(adv(), "pin earlier") || strings.Contains(adv(), "unpin") {
		t.Fatalf("pin actions advertised from the grid: %s", adv())
	}
	d.Key("up")
	if got := adv(); !strings.Contains(got, "]:pin later") || strings.Contains(got, "[:pin earlier") || !strings.Contains(got, "b:unpin") {
		t.Fatalf("first pin: %s", got)
	}
	d.Key("]", "]") // devices moves behind alice and Macs
	want := []string{"object:users:aaa111", "query:devices:", "resource:devices", "resource:users"}
	if got := t46PinIDs(h.pins); got[0] != want[0] || !strings.HasPrefix(got[1], want[1]) || got[2] != want[2] || got[3] != want[3] || h.pinCur != 2 {
		t.Fatalf("after ]]: %v cursor %d", got, h.pinCur)
	}
	d.Key("[")
	t46Restart(t)
	stored, err := config.LoadPins(t46ScopeA)
	if err != nil || len(stored) != 4 || stored[1].ID != "resource:devices" || stored[2].Kind != config.PinQuery {
		t.Fatalf("stored order after restart: %v (%v)", t46PinIDs(stored), err)
	}
	// Unpin the focused one (devices): it leaves the file, others keep order.
	d.Key("b")
	t46Restart(t)
	stored, _ = config.LoadPins(t46ScopeA)
	if got := t46PinIDs(stored); len(got) != 3 || got[0] != "object:users:aaa111" || got[2] != "resource:users" {
		t.Fatalf("stored after unpin: %v", got)
	}
	// Unpinning the object pin works too (typed save), and the last pin
	// closing the row hands focus back to the grid.
	d.Key("h", "b")
	d.Key("b", "b")
	if h.onPins || len(h.pins) != 0 {
		t.Fatalf("pins %v onPins=%v", t46PinIDs(h.pins), h.onPins)
	}
	if _, ok := tui.BindingMap(h.Bindings()).Dispatch(keyRune('[')); ok {
		t.Error("[ must be inactive with no pins")
	}
}

// Legacy bookmarks that could not become pins are announced once, as info.
func TestT46LegacyWarningsFlashOnce(t *testing.T) {
	e := newUXEnv(t)
	t46RealConfig(t, e, "tui:\n  bookmarks: [users, \"bad key!\", devices]\n")
	h := NewHomeScreen(tui.BuildRegistry())
	d := t36Mount(e, h, 140, 30, t46Session(t46ScopeA))
	if v := d.View(); !strings.Contains(v, `"bad key!"`) || !strings.Contains(v, "not a valid resource key") {
		t.Fatalf("warning not shown:\n%s", v)
	}
	if h.Init() != nil || h.Reveal() != nil {
		t.Error("the warning must not repeat")
	}
	if got := t46PinIDs(h.pins); len(got) != 2 {
		t.Errorf("valid legacy entries still migrate: %v", got)
	}
}

// Unreadable pins fall back to the legacy list and say so.
func TestT46UnreadablePinsFlash(t *testing.T) {
	e := newUXEnv(t)
	t46RealConfig(t, e, "tui:\n  bookmarks: [users]\n  pins:\n    - {id: nonsense, kind: resource, resource: users}\n")
	h := NewHomeScreen(tui.BuildRegistry())
	d := t36Mount(e, h, 140, 30, t46Session(t46ScopeA))
	if v := d.View(); !strings.Contains(v, "Pins could not be read") {
		t.Fatalf("unreadable pins not announced:\n%s", v)
	}
}

// Pin labels come from tenant object names; the Pinned row, the description
// and every flash print them through safe().
func TestT46PinLabelsAreSanitized(t *testing.T) {
	e := newUXEnv(t)
	hostile := "ev\x1b]0;pwned\x07il\u202egnp.exe\nnext"
	uxSwap(t, &pinLoader, func(config.PinScope) ([]config.Pin, error) {
		return []config.Pin{{ID: "object:users:x", Kind: config.PinObject, Resource: "users", ObjectID: "x", Label: hostile, Scope: t46ScopeA},
			{ID: "resource:ev\x1b[2Jil", Kind: config.PinResource, Resource: "ev\x1b[2Jil"}}, nil
	})
	var saved []config.Pin
	uxSwap(t, &pinSaver, func(_ config.PinScope, p []config.Pin) error { saved = p; return nil })
	h := NewHomeScreen(tui.BuildRegistry())
	d := t36Mount(e, h, 120, 30, t46Session(t46ScopeA))
	d.Key("up")
	for _, step := range []func(){func() {}, func() { d.Key("l") }, func() { d.Key("h", "]") }} {
		step()
		v := d.View()
		for _, bad := range []string{"\x1b", "\a", "\u202e", "pwned\x07"} {
			if strings.Contains(v, bad) {
				t.Fatalf("view leaks %q:\n%q", bad, v)
			}
		}
	}
	if len(saved) != 2 {
		t.Fatalf("move saved %d pins", len(saved))
	}
	// The stored label is the tenant's, untouched; only display is cleaned.
	if saved[1].Label != hostile {
		t.Errorf("sanitizing altered the stored label: %q", saved[1].Label)
	}
}

// The resolver turns every kind of pin into a destination and back.
func TestT46PinDestinationRoundTrip(t *testing.T) {
	for _, p := range []config.Pin{
		config.ResourcePin("users"),
		config.ObjectPin(t46ScopeA, "users", t36UserID, "user01"),
		config.QueryPin(t46ScopeA, "devices", "Stale", "mac", []config.PinFilter{{Field: "os", Op: "eq", Value: "macOS"}}, "-lastContact"),
	} {
		back, err := PinDestination(p).Pin(t46ScopeA)
		if err != nil || back.ID != p.ID || !reflect.DeepEqual(back.Filters, p.Filters) || back.Label != p.Label {
			t.Errorf("%s: %+v, %v", p.ID, back, err)
		}
	}
}

// Pins can come from tenant-facing producers (dashboard, palette) as the
// session package's destination; its query text is parsed, not trusted.
func TestT46DestinationValidation(t *testing.T) {
	r := NewDestinationResolver(tui.BuildRegistry())
	res := func(key string) session.Destination { return session.Destination{Resource: key} }
	bad := map[string]Destination{
		"unknown resource":    {Destination: res("nope")},
		"object in a bespoke": {Destination: session.Destination{Resource: "recipes", ID: "x"}},
		"query in a submenu":  {Destination: session.Destination{Resource: "reports", Query: "x"}},
		"object and query":    {Destination: session.Destination{Resource: "users", ID: "x", Query: "y"}},
		"control in id":       {Destination: session.Destination{Resource: "users", ID: "x\x1b[2J"}},
		"credential field":    {Destination: res("users"), Filters: []config.PinFilter{{Field: "password", Op: "eq", Value: "x"}}},
		"bad operator":        {Destination: res("users"), Filters: []config.PinFilter{{Field: "name", Op: "like", Value: "x"}}},
		"unfilterable value":  {Destination: res("users"), Filters: []config.PinFilter{{Field: "name", Op: "eq", Value: "a=b"}}},
		"empty":               {},
	}
	for name, d := range bad {
		if s, err := r.Screen(d); err == nil {
			t.Errorf("%s: resolved to %T", name, s)
		}
		cmd := r.Open(d)
		if f, ok := cmd().(tui.FlashMsg); !ok || !strings.HasPrefix(f.Text, "Cannot open: ") {
			t.Errorf("%s: open = %#v, want an error flash", name, cmd())
		}
	}
	// A nested child resolves by its own key, with and without a query.
	if s, err := r.Screen(Destination{Destination: res("reports-saved")}); err != nil || s.Title() != "Saved Reports" {
		t.Errorf("nested child: %v %v", s, err)
	}
	// The session package's text form: "~term" is a search, otherwise a filter.
	for q, check := range map[string]func(*ListScreen) bool{
		"~alice":         func(l *ListScreen) bool { return l.filterBar.SearchTerm() == "alice" },
		"department=Eng": func(l *ListScreen) bool { f := l.filterBar.Filters(); return len(f) == 1 && f[0].Value == "Eng" },
	} {
		msg, ok := r.OpenSession(session.Destination{Resource: "users", Query: q, Sort: "-username"})().(tui.PushScreenMsg)
		if !ok {
			t.Errorf("%q: not pushed", q)
			continue
		}
		if l, ok := msg.Screen.(*ListScreen); !ok || !check(l) || !l.table.SortDesc {
			t.Errorf("%q: %T", q, msg.Screen)
		}
	}
	if f, ok := r.OpenSession(session.Destination{Resource: "users", Query: "=="})().(tui.FlashMsg); !ok || f.Severity == 0 {
		t.Errorf("unparsable query: %#v", f)
	}
}
