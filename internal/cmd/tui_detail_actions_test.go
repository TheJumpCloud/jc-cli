package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	tuifetch "github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
)

// End-to-end through the real App and a real Bubble Tea program: the detail
// screen's Actions chooser over the production adapters (installTUIActions),
// against a fake JumpCloud over HTTP. Counts are of requests the server saw.

type e2eReq struct{ Method, Path, Query, Body string }

type e2eServer struct {
	mu     sync.Mutex
	reqs   []e2eReq
	locked map[string]bool
	URL    string
}

func newE2EServer(t *testing.T) *e2eServer {
	t.Helper()
	s := &e2eServer{locked: map[string]bool{}}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		s.mu.Lock()
		s.reqs = append(s.reqs, e2eReq{r.Method, r.URL.Path, r.URL.RawQuery, string(b)})
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if r.Method == http.MethodPut && len(parts) == 2 && parts[0] == "systemusers" {
			var v map[string]any
			_ = json.Unmarshal(b, &v)
			s.locked[parts[1]], _ = v["account_locked"].(bool)
		}
		locked := len(parts) == 2 && s.locked[parts[1]]
		s.mu.Unlock()
		if r.Method != http.MethodGet {
			if len(parts) == 3 && parts[2] == "associations" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = w.Write([]byte(`{}`))
			return
		}
		switch {
		case len(parts) == 2 && parts[0] == "systemusers":
			_, _ = w.Write([]byte(`{"_id":"` + parts[1] + `","username":"alice","email":"alice@example.com","account_locked":` + map[bool]string{true: "true", false: "false"}[locked] + `}`))
		case len(parts) == 2 && parts[0] == "systems" && (parts[1] == cD || parts[1] == cD2):
			_, _ = w.Write([]byte(`{"_id":"` + parts[1] + `","hostname":"JDOE-MBP","displayName":"JDOE-MBP","os":"Mac OS X"}`))
		case len(parts) == 2 && parts[0] == "commands":
			_, _ = w.Write([]byte(`{"_id":"` + parts[1] + `","name":"Update Agents"}`))
		case len(parts) == 2 && parts[0] == "applications":
			_, _ = w.Write([]byte(`{"_id":"` + parts[1] + `","name":"slack","displayLabel":"Slack"}`))
		case len(parts) == 3 && parts[0] == "users" && parts[2] == "associations":
			_, _ = w.Write([]byte(`[{"to":{"id":"` + cApp + `","type":"application"}}]`))
		case len(parts) == 3 && parts[2] == "memberof":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
		}
	}))
	t.Cleanup(ts.Close)
	s.URL = ts.URL
	return s
}

func (s *e2eServer) writes() []e2eReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []e2eReq
	for _, r := range s.reqs {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func (s *e2eServer) all() []e2eReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]e2eReq(nil), s.reqs...)
}

func (s *e2eServer) count(method string) int {
	n := 0
	for _, r := range s.all() {
		if r.Method == method {
			n++
		}
	}
	return n
}

// syncModel lets the test read the view while the program runs.
type syncModel struct {
	mu sync.Mutex
	m  tea.Model
}

func (s *syncModel) Init() tea.Cmd { s.mu.Lock(); defer s.mu.Unlock(); return s.m.Init() }
func (s *syncModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c tea.Cmd
	s.m, c = s.m.Update(msg)
	return s, c
}
func (s *syncModel) View() string { s.mu.Lock(); defer s.mu.Unlock(); return s.m.View() }

type e2eApp struct {
	t    *testing.T
	p    *tea.Program
	m    *syncModel
	srv  *e2eServer
	sess *session.Session
}

// newE2E mounts a detail screen for resource key/id under the App, with the
// production action adapters and the hook `jc tui` installs.
func newE2E(t *testing.T, role, key, id, name string) *e2eApp {
	t.Helper()
	srv := newE2EServer(t)
	prev := screen.DetailActions
	screen.DetailActions = screen.ActionsProvider
	t.Cleanup(func() { screen.DetailActions = prev })

	clients := testClients(srv.URL)
	f := &tuifetch.Fetcher{Cache: tuifetch.NewCache(), NewV1Client: clients.V1, NewV2Client: clients.V2}
	sess := session.New(session.Options{Profile: "default", Role: role, Lookup: tuiCommandClass, Fetcher: f})
	sess.WithActions(newTUIActions(sess, clients, NewRootCmd()))

	det := screen.NewDetailScreen(tui.RegistryByKey()[key], id, name)
	det.SetFetcher(f)
	m := &syncModel{m: tui.NewApp(det, sess)}
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignals(), tea.WithoutRenderer())
	done := make(chan struct{})
	go func() { _, _ = p.Run(); close(done) }()
	t.Cleanup(func() { p.Quit(); <-done })
	a := &e2eApp{t: t, p: p, m: m, srv: srv, sess: sess}
	p.Send(tea.WindowSizeMsg{Width: 100, Height: 30})
	a.waitFor("Fields") // the record has loaded: the tabs are drawn
	return a
}

func (a *e2eApp) view() string { return a.m.View() }

func (a *e2eApp) waitFor(want string) {
	a.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(a.view(), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.t.Fatalf("never saw %q:\n%s", want, a.view())
}

// idle waits long enough for stray requests to show up; assertions of zero are
// only ever weakened by a slow machine, never made to fail by it.
func (a *e2eApp) idle() { time.Sleep(250 * time.Millisecond) }

func e2eKey(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

func (a *e2eApp) key(keys ...string) {
	for _, k := range keys {
		a.p.Send(e2eKey(k))
		time.Sleep(15 * time.Millisecond)
	}
}

func (a *e2eApp) typeText(s string) {
	for _, r := range s {
		if r == ' ' {
			a.p.Send(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		} else {
			a.p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// choose opens the chooser and moves to the row containing label.
func (a *e2eApp) choose(label string) {
	a.t.Helper()
	a.key("A")
	a.waitFor("enter:choose")
	for i := 0; i < 20; i++ {
		if strings.Contains(focusLine(a.view()), label) {
			a.key("enter")
			return
		}
		a.key("j")
		time.Sleep(20 * time.Millisecond)
	}
	a.t.Fatalf("no chooser row %q:\n%s", label, a.view())
}

func focusLine(view string) string {
	g := style.Glyphs().Selected
	for _, l := range strings.Split(view, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), g) {
			return l
		}
	}
	return ""
}

func e2eFooter(view string) string {
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	return lines[len(lines)-1]
}

// user lock: chooser, typed name, then exactly one PUT and the read-back GET.
func TestTUIDetailUserLockWritesOnceAndReadsBack(t *testing.T) {
	a := newE2E(t, "", "users", cU, "alice")
	a.choose("Lock account")
	a.waitFor("Type alice then enter")
	if got := a.srv.writes(); len(got) != 0 {
		t.Fatalf("writes during review: %v", got)
	}
	a.typeText("alice")
	a.key("enter")
	a.waitFor("y:confirm")
	a.key("y")
	a.waitFor("Lock account alice: applied")
	a.idle()
	w := a.srv.writes()
	if len(w) != 1 || w[0].Method != http.MethodPut || w[0].Path != "/systemusers/"+cU || !strings.Contains(w[0].Body, `"account_locked":true`) {
		t.Fatalf("writes = %+v", w)
	}
	// The read-back: a GET of the user after the PUT.
	all, sawPut, readBack := a.srv.all(), false, false
	for _, r := range all {
		if r.Method == http.MethodPut {
			sawPut = true
		} else if sawPut && r.Method == http.MethodGet && r.Path == "/systemusers/"+cU {
			readBack = true
		}
	}
	if !readBack {
		t.Fatalf("no read-back GET after the PUT: %+v", all)
	}
	// The screen shows the new state after its refresh.
	a.waitFor("account_locked  true")
}

// device erase: a plain y writes nothing; the typed hostname then makes one
// write, and the result says queued, never done.
func TestTUIDetailDeviceEraseNeedsTypedPhraseAndReadsQueued(t *testing.T) {
	a := newE2E(t, "", "devices", cD, "JDOE-MBP")
	a.choose("Erase device")
	a.waitFor("Type JDOE-MBP then enter")
	a.key("y", "y", "enter", "y")
	a.idle()
	if w := a.srv.writes(); len(w) != 0 {
		t.Fatalf("a plain y wrote: %+v", w)
	}
	a.key("backspace", "backspace", "backspace", "backspace") // the typed y's
	a.typeText("JDOE-MBP")
	a.key("enter")
	a.waitFor("y:confirm")
	a.key("y")
	a.waitFor("queued, not yet run")
	a.idle()
	w := a.srv.writes()
	if len(w) != 1 || w[0].Method != http.MethodPost || w[0].Path != "/systems/"+cD+"/command/builtin/erase" {
		t.Fatalf("writes = %+v", w)
	}
	if v := a.view(); strings.Contains(v, "erased") || strings.Contains(v, ": applied") {
		t.Fatalf("a queued erase reads as done:\n%s", v)
	}
}

// D on Associations removes the link: one association POST (op remove) and the
// object is never deleted.
func TestTUIDetailRemoveLinkIsOneUnbindNeverADelete(t *testing.T) {
	a := newE2E(t, "", "users", cU, "alice")
	a.key("tab")
	a.waitFor("User Groups")
	a.key("l") // Applications: a graph association
	a.waitFor("D:remove link")
	a.key("D")
	a.waitFor("Type unbind alice from Slack then enter")
	if v := a.view(); strings.Contains(v, `Delete "alice"`) {
		t.Fatalf("D opened the object delete:\n%s", v)
	}
	a.key("y", "enter", "y")
	a.idle()
	if w := a.srv.writes(); len(w) != 0 {
		t.Fatalf("wrote without the typed phrase: %+v", w)
	}
	a.key("backspace", "backspace")
	a.typeText("unbind alice from Slack")
	a.key("enter")
	a.waitFor("y:confirm")
	a.key("y")
	a.waitFor("Remove link alice: applied")
	a.idle()
	w := a.srv.writes()
	if len(w) != 1 || w[0].Method != http.MethodPost || w[0].Path != "/users/"+cU+"/associations" {
		t.Fatalf("writes = %+v", w)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(w[0].Body), &body); err != nil || body["op"] != "remove" || body["type"] != "application" || body["id"] != cApp {
		t.Fatalf("association body %q (%v)", w[0].Body, err)
	}
	if n := a.srv.count(http.MethodDelete); n != 0 {
		t.Fatalf("%d DELETE requests: the object was deleted", n)
	}
}

// Group membership is not a graph link: D explains and writes nothing.
func TestTUIDetailRemoveLinkRefusedForMembership(t *testing.T) {
	a := newE2E(t, "", "users", cU, "alice")
	a.key("tab")
	a.waitFor("User Groups")
	a.key("D")
	a.waitFor("Remove link")
	a.idle()
	if w := a.srv.writes(); len(w) != 0 || strings.Contains(a.view(), "then enter") {
		t.Fatalf("membership D wrote or opened a review: %+v\n%s", w, a.view())
	}
}

// read_only advertises nothing and every action key is inert.
func TestTUIDetailReadOnlyShowsNoActions(t *testing.T) {
	a := newE2E(t, "read_only", "users", cU, "alice")
	if f := e2eFooter(a.view()); strings.Contains(f, "A:") || strings.Contains(f, "D:") || strings.Contains(f, "e:edit") {
		t.Fatalf("read_only footer advertises writes: %q", f)
	}
	a.key("A", ".", "tab", "l", "D")
	a.idle()
	if v := a.view(); strings.Contains(v, "Actions for") || strings.Contains(v, "then enter") {
		t.Fatalf("read_only opened an action:\n%s", v)
	}
	if w := a.srv.writes(); len(w) != 0 {
		t.Fatalf("read_only wrote: %+v", w)
	}
}

// Every action the production registry offers for a detail opens a review or a
// target picker when chosen; none is a dead key or a failure.
func TestTUIDetailEveryOfferedActionReacts(t *testing.T) {
	for _, c := range []struct{ key, id, name string }{{"users", cU, "alice"}, {"devices", cD, "JDOE-MBP"}, {"commands", cC, "Update Agents"}} {
		t.Run(c.key, func(t *testing.T) {
			a := newE2E(t, "", c.key, c.id, c.name)
			a.key("A")
			a.waitFor("enter:choose")
			rows := chooserRows(a.view())
			if len(rows) == 0 {
				t.Fatalf("no actions offered:\n%s", a.view())
			}
			a.key("esc")
			for _, label := range rows {
				before := a.view()
				a.choose(label)
				deadline := time.Now().Add(3 * time.Second)
				ok := false
				for time.Now().Before(deadline) && !ok {
					v := a.view()
					ok = v != before && !strings.Contains(v, "enter:choose") && !strings.Contains(v, "preparing the review") &&
						(strings.Contains(v, "then enter") || strings.Contains(v, "y:confirm") || strings.Contains(v, "enter:open") || strings.Contains(v, "/:filter") || strings.Contains(v, "No "))
					time.Sleep(10 * time.Millisecond)
				}
				if !ok {
					t.Fatalf("%s did nothing:\n%s", label, a.view())
				}
				if strings.Contains(a.view(), "Review failed") {
					t.Fatalf("%s: review failed:\n%s", label, a.view())
				}
				a.key("esc")
				a.waitFor(c.name)
				if strings.Contains(a.view(), "then enter") || strings.Contains(a.view(), "y:confirm") {
					a.key("esc")
				}
			}
			if w := a.srv.writes(); len(w) != 0 {
				t.Fatalf("choosing and cancelling wrote: %+v", w)
			}
		})
	}
}

// Every destructive action the registry offers needs the typed phrase: typing
// owns the keys, a plain y writes nothing, and only the phrase arms the plan.
func TestTUIDestructiveActionsRequireTypedConfirmation(t *testing.T) {
	for _, c := range contracts() {
		if commandClass[c.path] != ClassDestructive {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			srv, rec := newWireServer(t)
			s := testSession("")
			s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
			act := offered(t, s, c)
			plan, err := act.Preview(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			ran := 0
			conf := component.NewConfirm(s, plan, func(a session.Action) { ran++ })
			if conf.Phase() != component.PhaseTyping {
				t.Fatalf("a destructive action (%s) is not asking for typing", c.path)
			}
			for _, k := range []string{"y", "Y", "enter", "y"} {
				conf.Update(e2eKey(k))
			}
			if ran != 0 || len(rec.writes()) != 0 {
				t.Fatalf("confirmed without the phrase (callbacks %d, writes %v)", ran, rec.writes())
			}
			phrase := plan.Details().Phrase
			if phrase == "" || strings.ContainsFunc(phrase, unicode.IsControl) {
				t.Fatalf("phrase %q", phrase)
			}
			// Typing the phrase arms it; only lowercase y then runs it, once.
			for i := 0; i < 4; i++ {
				conf.Update(e2eKey("backspace"))
			}
			for _, r := range phrase {
				if r == ' ' {
					conf.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
				} else {
					conf.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				}
			}
			conf.Update(e2eKey("enter"))
			if conf.Phase() != component.PhaseArmed {
				t.Fatalf("phrase %q did not arm the plan", phrase)
			}
			conf.Update(e2eKey("Y"))
			if ran != 0 {
				t.Fatal("capital Y confirmed")
			}
			conf.Update(e2eKey("y"))
			if ran != 1 {
				t.Fatalf("callbacks = %d", ran)
			}
		})
	}
}

// chooserRows are the action rows of the open chooser, in order.
func chooserRows(view string) []string {
	var rows []string
	in := false
	for _, l := range strings.Split(view, "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), style.Glyphs().Selected))
		switch {
		case strings.Trim(t, "─-") == "" && len(t) > 20: // a horizontal rule, in either glyph set
			in = !in && len(rows) == 0
		case in && t != "":
			rows = append(rows, strings.TrimSuffix(t, " [destructive]"))
		}
	}
	return rows
}
