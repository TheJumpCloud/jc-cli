package screen

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// t36Dash stands in for the dashboard behind F2: the real one starts a 10s
// refresh timer that the harness would wait out. Its own tests cover it.
type t36Dash struct{}

func (t36Dash) Init() tea.Cmd                         { return nil }
func (d t36Dash) Update(tea.Msg) (tea.Model, tea.Cmd) { return d, nil }
func (t36Dash) View() string                          { return "dashboard stand-in" }
func (t36Dash) Title() string                         { return "Dashboard" }

// t36Mount is t26Mount plus the F2 global that `jc tui` installs in cmd.
func t36Mount(e *uxEnv, root tui.Screen, w, h int, sess *session.Session) *uxDriver {
	t36Routes(e) // first registration wins, so a state's own override must come before this
	e.injectFetcher(root)
	app := tui.NewApp(root, sess)
	app.NewHelpScreen = func() tui.Screen { return NewHelpScreen() }
	app.InstallGlobal(binding.Binding{Key: tui.ContractKeyMap.Dashboard, Group: "Global", Priority: 12, Enabled: app.BrowseMode, Handler: func() tea.Cmd {
		return func() tea.Msg { return tui.PushScreenMsg{Screen: t36Dash{}} }
	}})
	d := &uxDriver{t: e.t, env: e, app: app}
	d.add(app.Init())
	d.Resize(w, h)
	d.Settle()
	return d
}

// t36Routes is the shared tenant plus the writes a state may legitimately make
// (all faked; none can leave the process).
func t36Routes(e *uxEnv) {
	uxRoutes(e)
	rows := uxUsers(3)
	e.Net.On("GET", "/api/systemusers/"+t36UserID, uxJSON(string(rows[0])))
	e.Net.On("DELETE", "/api/systemusers/"+t36UserID, uxJSON(`{}`))
	e.Net.On("GET", "/api/v2/users/"+t36UserID+"/associations", uxArray(uxAssociations(3)))
	e.Net.On("GET", "/api/v2/users/"+t36UserID+"/memberof", uxArray(uxMemberOf(3)))
	// File exports land here, never in the repository.
	_ = os.MkdirAll(e.Dir+"/Downloads", 0o755)
}

type t36State struct {
	name  string
	min   int // advertised keys that must have been exercised; guards against a vacuous probe
	build func(e *uxEnv, w, h int) (*uxDriver, tui.Screen)
}

// t36FooterKeys reads "key:action" words, including the F-keys uxHintKeys skips.
func t36FooterKeys(footer string) []string {
	keys := uxHintKeys(footer)
	for _, w := range strings.Fields(footer) {
		for _, f := range []string{"f1", "f2"} {
			if strings.HasPrefix(strings.ToLower(w), f+":") {
				keys = append(keys, f)
			}
		}
	}
	return keys
}

// t36BindingKeys is the first key of every active, advertised binding of s.
func t36BindingKeys(s tui.Screen) []string {
	p, ok := s.(tui.BindingProvider)
	if !ok {
		return nil
	}
	var keys []string
	for _, b := range p.Bindings() {
		h := b.Key.Help()
		if b.Active() && h.Key != "" && h.Desc != "" {
			keys = append(keys, b.Key.Keys()[0])
		}
	}
	return keys
}

// t36PressAll presses every key a state advertises (footer at the given size,
// and every advertised binding of its screen) on a fresh build and requires an
// observable reaction: a view change, a recorded side effect, or quit.
func t36PressAll(t *testing.T, st t36State, w, h int) []string {
	e := newUXEnv(t)
	base, scr := st.build(e, w, h)
	seen := map[string]bool{}
	var keys []string
	for _, k := range append(t36FooterKeys(uxFooter(base.View())), t36BindingKeys(scr)...) {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	if len(keys) < st.min || (st.min == 0 && len(keys) != 0) {
		t.Fatalf("%s: only %d advertised keys %v, want at least %d\n%s", st.name, len(keys), keys, st.min, base.View())
	}
	for _, k := range keys {
		d, _ := st.build(e, w, h)
		before, logN := d.View(), e.Log.Len()
		d.Key(k)
		mid := d.View()
		d.Settle()
		after := d.View()
		if !(d.Quit() || mid != before || after != before || e.Log.Len() != logN) {
			t.Errorf("%s @%dx%d: advertised key %q did nothing\n%s", st.name, w, h, k, before)
		}
	}
	return keys
}

func t36States() []t36State {
	users := func(e *uxEnv) tui.ResourceEntry { return uxEntry(e.t, "users") }
	list := func(sess func() *session.Session, setup func(*uxDriver)) func(*uxEnv, int, int) (*uxDriver, tui.Screen) {
		return func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			l := NewListScreen(users(e))
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, sess())
			d.Send(tui.PushScreenMsg{Screen: l})
			d.Settle()
			if setup != nil {
				setup(d)
			}
			return d, l
		}
	}
	detail := func(sess func() *session.Session, setup func(*uxDriver)) func(*uxEnv, int, int) (*uxDriver, tui.Screen) {
		return func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			s := NewDetailScreen(users(e), t36UserID, "user01")
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, sess())
			d.Send(tui.PushScreenMsg{Screen: s})
			d.Settle()
			if setup != nil {
				setup(d)
			}
			return d, s
		}
	}
	rw := t36WritableSession
	ro := func() *session.Session { return t26Session("read_only") }
	return []t36State{
		{"home", 5, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			s := NewHomeScreen(tui.BuildRegistry())
			return t36Mount(e, s, w, h, rw()), s
		}},
		{"home filter", 2, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			s := NewHomeScreen(tui.BuildRegistry())
			d := t36Mount(e, s, w, h, rw())
			d.Key("/")
			d.Type("po")
			return d, s
		}},
		{"list loaded", 8, list(rw, nil)},
		{"list empty", 4, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			e.Net.On("GET", "/api/systemusers", uxV1Results(nil))
			return list(rw, nil)(e, w, h)
		}},
		{"list error", 4, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			e.Net.On("GET", "/api/systemusers", uxStatus(http.StatusForbidden, `{"message":"forbidden by fixture"}`))
			return list(rw, nil)(e, w, h)
		}},
		{"list filter typing", 2, list(rw, func(d *uxDriver) { d.Key("/"); d.Type("department=Engineering") })},
		{"list filtered", 8, list(rw, func(d *uxDriver) {
			d.Key("/")
			d.Type("department=Engineering")
			d.Key("enter", "esc")
			d.Settle()
		})},
		{"list export prompt", 4, list(rw, func(d *uxDriver) { d.Key("ctrl+e") })},
		{"list read_only", 6, list(ro, nil)},
		{"detail fields", 8, detail(rw, nil)},
		{"detail associations", 5, detail(rw, func(d *uxDriver) { d.Key("tab"); d.Settle() })},
		{"detail delete typed", 2, detail(rw, func(d *uxDriver) { d.Key("D"); d.Type("user01") })},
		{"detail delete armed", 2, detail(rw, func(d *uxDriver) { d.Key("D"); d.Type("user01"); d.Key("enter") })},
		{"detail export prompt", 3, detail(rw, func(d *uxDriver) { d.Key("ctrl+e") })},
		{"detail error", 3, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			e.Net.On("GET", "/api/systemusers/"+t36UserID, uxStatus(http.StatusNotFound, `{"message":"gone by fixture"}`))
			return detail(rw, nil)(e, w, h)
		}},
		{"detail read_only", 5, detail(ro, nil)},
		{"detail all fields", 8, detail(rw, func(d *uxDriver) { d.Key("a") })},
		{"detail long scrolled", 8, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			s := NewDetailScreen(users(e), uxLongUserID, "longuser")
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, rw())
			d.Send(tui.PushScreenMsg{Screen: s})
			d.Settle()
			d.Key("j", "j", "j")
			return d, s
		}},
		{"detail associations empty", 5, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			e.Net.On("GET", "/api/v2/users/"+t36UserID+"/memberof", uxArray(nil))
			return detail(rw, func(d *uxDriver) { d.Key("tab"); d.Settle() })(e, w, h)
		}},
		{"detail refresh failed", 6, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			// Routes registered first win across the probe's repeated builds, so the
			// counter is package-level and reset per build.
			t43DetailGETs = 0
			e.Net.On("GET", "/api/systemusers/"+t36UserID, func(r *http.Request, b []byte) (int, string) {
				t43DetailGETs++
				if t43DetailGETs > 1 {
					return http.StatusInternalServerError, `{"message":"boom"}`
				}
				return http.StatusOK, string(uxUsers(1)[0])
			})
			return detail(rw, func(d *uxDriver) { d.Key("r"); d.Settle() })(e, w, h)
		}},
		{"detail non-user delete armed", 2, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			e.Net.On("GET", "/api/v2/iplists/ip1", uxJSON(`{"id":"ip1","name":"Office"}`))
			e.Net.On("DELETE", "/api/v2/iplists/ip1", uxJSON(`{}`))
			s := NewDetailScreen(uxEntry(e.t, "iplists"), "ip1", "Office")
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, rw())
			d.Send(tui.PushScreenMsg{Screen: s})
			d.Settle()
			d.Key("D")
			d.Type("Office") // every destructive class types its target name now
			d.Key("enter")
			return d, s
		}},
		{"form", 1, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			l := NewListScreen(users(e))
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, rw())
			d.Send(tui.PushScreenMsg{Screen: l})
			d.Settle()
			d.Key("n")
			d.Settle()
			return d, nil // legacy screen: its footer shows only the shell
		}},
		{"help open", 0, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			d, s := detail(rw, func(d *uxDriver) { d.Key("f1"); d.Settle() })(e, w, h)
			_ = s
			return d, nil
		}},
		{"event detail", 4, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			s := NewEventDetailScreen(testEvent)
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, rw())
			d.Send(tui.PushScreenMsg{Screen: s})
			d.Settle()
			return d, s
		}},
		{"event export prompt", 3, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			s := NewEventDetailScreen(testEvent)
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, rw())
			d.Send(tui.PushScreenMsg{Screen: s})
			d.Settle()
			d.Key("ctrl+e")
			return d, s
		}},
	}
}

// t43DetailGETs counts reads of the user the "detail refresh failed" state loads.
var t43DetailGETs int

// Every key a real screen state advertises, at 80x24, must do something.
func TestUXT36EveryAdvertisedKeyReacts(t *testing.T) {
	for _, st := range t36States() {
		t.Run(st.name, func(t *testing.T) {
			keys := t36PressAll(t, st, 80, 24)
			t.Logf("%s: pressed %v", st.name, keys)
		})
	}
}

// The help modal: F1 opens it from anywhere, esc/F1/? close it, and a key the
// modal does not own cannot reach the screen underneath.
func TestUXT36HelpOpenKeys(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	mk := func() (*uxDriver, *DetailScreen) {
		s := NewDetailScreen(uxEntry(t, "users"), t36UserID, "user01")
		d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 80, 24, t36WritableSession())
		d.Send(tui.PushScreenMsg{Screen: s})
		d.Settle()
		return d, s
	}
	d, _ := mk()
	closed := d.View()
	d.Key("f1")
	d.Settle()
	open := d.View()
	if !strings.Contains(open, "Keyboard Shortcuts") || open == closed {
		t.Fatalf("F1 did not open help:\n%s", open)
	}
	for _, need := range []string{"D", "delete", "y", "copy id", "ctrl+e", "ctrl+o", "q", "quit"} {
		if !strings.Contains(open, need) {
			t.Errorf("help lacks %q:\n%s", need, open)
		}
	}
	if strings.Contains(open, "scroll") {
		t.Errorf("help that fits must not offer scrolling:\n%s", open)
	}
	// A short terminal makes the list overflow; then scrolling is offered and works.
	small, _ := mk()
	small.Resize(80, 16)
	small.Key("f1")
	small.Settle()
	top := small.View()
	if !strings.Contains(top, "Up/Down: scroll") {
		t.Fatalf("overflowing help must offer scrolling:\n%s", top)
	}
	small.Key("down", "down", "down", "down", "down", "down")
	if small.View() == top {
		t.Error("down did not scroll an overflowing help list")
	}
	before := e.Log.Len()
	d.Key("D", "q", "y", "c")
	d.Settle()
	if d.Quit() || strings.Contains(d.View(), `Delete "user01"`) || e.Log.Len() != before || !strings.Contains(d.View(), "Keyboard Shortcuts") {
		t.Fatalf("keys leaked through the help modal:\n%s", d.View())
	}
	for _, k := range []string{"esc", "f1", "?"} {
		d, _ := mk()
		d.Key("f1")
		d.Settle()
		d.Key(k)
		d.Settle()
		if v := d.View(); strings.Contains(v, "Keyboard Shortcuts") || v != closed {
			t.Errorf("%s did not close help:\n%s", k, v)
		}
	}
}

// F1 works while a text field owns the keyboard, and ? is literal text there.
func TestUXT36HelpWhileTyping(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 80, 24, t36WritableSession())
	d.Key("/")
	d.Type("a?")
	if !strings.Contains(d.View(), "a?") || strings.Contains(d.View(), "Keyboard Shortcuts") {
		t.Fatalf("? was not literal in the filter:\n%s", d.View())
	}
	d.Key("f1")
	d.Settle()
	if !strings.Contains(d.View(), "Keyboard Shortcuts") {
		t.Fatalf("F1 did not open help over a text field:\n%s", d.View())
	}
}
