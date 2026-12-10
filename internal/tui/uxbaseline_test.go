package tui_test

// T-1.3 App-level baseline: how the real tui.App routes delayed completions
// between real screens. Uses only exported API (the in-package harness in
// screen/uxfixture_test.go cannot be imported), so it carries a deliberately
// small copy of the driver: keys, held completions, fake transport.
//
// Witnesses are written next to the screen ones:
//
//	internal/tui/screen/testdata/ux-before/app-*.txt
//
// Flags: -update rewrites them, -ux-check compares (default: determinism and
// existence only). They record CURRENT behaviour. UX-01 (results lost while a
// screen is covered) was fixed by T-1.1's frame-scoped routing, so the two
// delayed-completion flows now assert that the covered screen receives its result.

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/spf13/viper"
)

var (
	uxAppUpdate = func() func() bool {
		if f := flag.Lookup("update"); f != nil {
			return func() bool { return f.Value.String() == "true" }
		}
		b := flag.Bool("update", false, "rewrite internal/tui/screen/testdata/ux-before witnesses")
		return func() bool { return *b }
	}()
	uxAppCheck = flag.Bool("ux-check", false, "compare App-level baseline witnesses with the stored ux-before files")
)

const uxAppHost = "uxfake.invalid"

// uxAppNet is an in-memory transport; any other host fails the test.
type uxAppNet struct {
	t    *testing.T
	reqs []string
}

func (n *uxAppNet) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != uxAppHost {
		n.t.Errorf("uxbaseline: refused non-fake request %s %s", req.Method, req.URL)
		return nil, fmt.Errorf("refused host %q", req.URL.Host)
	}
	n.reqs = append(n.reqs, req.Method+" "+req.URL.Path)
	status, body := http.StatusOK, `[]`
	switch p := req.URL.Path; {
	case strings.HasSuffix(p, "/systemusers"):
		var rows []string
		for i := 1; i <= 40; i++ {
			rows = append(rows, fmt.Sprintf(`{"_id":"u%03d","username":"user%02d","email":"user%02d@example.com","firstname":"F%02d","lastname":"L%02d","activated":true,"suspended":false}`, i, i, i, i, i))
		}
		body = fmt.Sprintf(`{"results":[%s],"totalCount":40}`, strings.Join(rows, ","))
	case strings.HasSuffix(p, "/systems"), strings.HasSuffix(p, "/commands"), strings.HasSuffix(p, "/applications"):
		body = `{"results":[],"totalCount":0}`
	case strings.HasSuffix(p, "/events/count"):
		body = `{"count":7}`
	}
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Header: http.Header{"Content-Type": []string{"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: req,
	}, nil
}

func (n *uxAppNet) fetcher() *fetch.Fetcher {
	mk := func(base string) *api.Client {
		c := api.NewClientWithKey("ux-fake-key")
		c.HTTP = &http.Client{Transport: n, Timeout: 5 * time.Second}
		c.BaseURL = base
		return c
	}
	return &fetch.Fetcher{
		Cache:       fetch.NewCache(),
		NewV1Client: func() (*api.V1Client, error) { return &api.V1Client{Client: mk("https://" + uxAppHost + "/api")}, nil },
		NewV2Client: func() (*api.V2Client, error) {
			return &api.V2Client{Client: mk("https://" + uxAppHost + "/api/v2")}, nil
		},
		NewInsights: func() (*api.InsightsClient, error) {
			return &api.InsightsClient{Client: mk("https://" + uxAppHost + "/insights/directory/v1")}, nil
		},
	}
}

// uxAppHome stands in for the home screen (the real one starts a dashboard with
// a non-injectable fetcher on `d`).
type uxAppHome struct{}

func (uxAppHome) Init() tea.Cmd                         { return nil }
func (h uxAppHome) Update(tea.Msg) (tea.Model, tea.Cmd) { return h, nil }
func (uxAppHome) View() string                          { return "home" }
func (uxAppHome) Title() string                         { return "Home" }

// uxApp drives a tui.App; commands run only when collect is called.
type uxApp struct {
	t       *testing.T
	app     *tui.App
	net     *uxAppNet
	w, h    int
	pending []tea.Cmd
	held    []tea.Msg
	timers  sync.WaitGroup // timer commands collect stopped waiting for
}

func uxIsolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for k, v := range map[string]string{
		"HOME": dir, "USERPROFILE": dir, "XDG_CONFIG_HOME": dir + "/.config", "NO_COLOR": "1", "TZ": "UTC",
		"LC_ALL": "en_US.UTF-8", "RUNEWIDTH_EASTASIAN": "0", "JC_API_KEY": "", "JC_PROFILE": "", "JC_REGION": "",
		"JC_API_BASE_URL": "https://" + uxAppHost + "/api", "JC_API_V2_BASE_URL": "https://" + uxAppHost + "/api/v2",
		"JC_INSIGHTS_BASE_URL": "https://" + uxAppHost + "/insights/directory/v1", "JC_NO_UPDATE_CHECK": "1",
	} {
		t.Setenv(k, v)
	}
	viper.Reset()
	t.Cleanup(viper.Reset)
	prof := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(prof) })
}

func newUXApp(t *testing.T, w, h int) *uxApp {
	uxIsolate(t)
	app := tui.NewApp(uxAppHome{})
	app.NewHelpScreen = func() tui.Screen { return screen.NewHelpScreen() }
	a := &uxApp{t: t, app: app, net: &uxAppNet{t: t}, w: w, h: h}
	// A timer command cannot be cancelled; wait so none outlives the test.
	t.Cleanup(a.timers.Wait)
	a.send(tea.WindowSizeMsg{Width: w, Height: h})
	return a
}

func (a *uxApp) send(msg tea.Msg) {
	_, cmd := a.app.Update(msg)
	if cmd != nil {
		a.pending = append(a.pending, cmd)
	}
}

func (a *uxApp) key(names ...string) {
	for _, n := range names {
		switch n {
		case "esc":
			a.send(tea.KeyMsg{Type: tea.KeyEsc})
		case "tab":
			a.send(tea.KeyMsg{Type: tea.KeyTab})
		default:
			a.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(n)})
		}
	}
}

// uxUnwrap strips the envelopes (routedMsg, groupMsg) tui.App puts on command
// results. They are unexported and the package offers no way to open them, so
// the msg field is read through reflect.
func uxUnwrap(m tea.Msg) tea.Msg {
	for {
		v := reflect.ValueOf(m)
		if v.Kind() != reflect.Struct {
			return m
		}
		if n := v.Type().String(); n != "tui.routedMsg" && n != "tui.groupMsg" {
			return m
		}
		p := reflect.New(v.Type()).Elem()
		p.Set(v)
		f := p.FieldByName("msg")
		m = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface()
	}
}

// uxRelease copies a groupMsg with an empty payload: delivering it counts a
// dropped member as finished so the group's queued navigation still runs.
func uxRelease(m tea.Msg) (tea.Msg, bool) {
	v := reflect.ValueOf(m)
	if v.Kind() != reflect.Struct || v.Type().String() != "tui.groupMsg" {
		return nil, false
	}
	p := reflect.New(v.Type()).Elem()
	p.Set(v)
	f := p.FieldByName("msg")
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(reflect.Zero(f.Type()))
	return p.Interface(), true
}

// uxBlockedOnTimer reports whether goroutine gid is asleep inside a tea.Tick,
// tea.Every or cursor-blink closure. App wraps every command, so the closure
// of the command itself no longer names the timer; the stack does.
func uxBlockedOnTimer(gid int64) bool {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	for _, block := range strings.Split(string(buf), "\n\n") {
		var id int64
		if _, err := fmt.Sscanf(block, "goroutine %d ", &id); err != nil || id != gid {
			continue
		}
		return strings.Contains(block, "bubbletea.Tick.") || strings.Contains(block, "bubbletea.Every.") || strings.Contains(block, "/cursor.")
	}
	return false
}

func uxGoroutineID() int64 {
	var buf [64]byte
	var id int64
	_, _ = fmt.Sscanf(string(buf[:runtime.Stack(buf[:], false)]), "goroutine %d ", &id)
	return id
}

// collect runs pending commands (batches expanded) and holds their results
// without delivering them. A command still running is a timer if its stack
// says so (skipped; it ends when it fires) and unexpected blocking I/O after
// 2s. Spinner and cursor messages are dropped, never delivered.
func (a *uxApp) collect() {
	cmds := a.pending
	a.pending = nil
	for round := 0; len(cmds) > 0 && round < 8; round++ {
		var next []tea.Cmd
		for _, c := range cmds {
			if c == nil {
				continue
			}
			done := make(chan tea.Msg, 1)
			var gid int64
			started := make(chan struct{})
			go func() { gid = uxGoroutineID(); close(started); done <- c() }()
			<-started
			var m tea.Msg
			deadline := time.Now().Add(2 * time.Second)
		wait:
			for {
				select {
				case m = <-done:
					break wait
				case <-time.After(time.Millisecond):
					if uxBlockedOnTimer(gid) {
						a.timers.Add(1)
						go func() { <-done; a.timers.Done() }()
						break wait
					}
					if time.Now().After(deadline) {
						a.t.Errorf("uxbaseline: command did not finish (unexpected blocking I/O)")
						break wait
					}
				}
			}
			if b, ok := m.(tea.BatchMsg); ok {
				next = append(next, b...)
				continue
			}
			if m == nil {
				continue
			}
			if n := fmt.Sprintf("%T", uxUnwrap(m)); strings.HasPrefix(n, "spinner.") || strings.HasPrefix(n, "cursor.") {
				if rel, ok := uxRelease(m); ok {
					a.held = append(a.held, rel)
				}
				continue
			}
			a.held = append(a.held, m)
		}
		cmds = next
	}
}

func uxNav(m tea.Msg) bool {
	switch uxUnwrap(m).(type) {
	case tui.PushScreenMsg, tui.PopScreenMsg, tui.ReplaceScreenMsg:
		return true
	}
	return false
}

func (a *uxApp) deliver(pred func(tea.Msg) bool) {
	held := a.held
	a.held = nil
	for _, m := range held {
		if pred(m) {
			a.send(m)
		} else {
			a.held = append(a.held, m)
		}
	}
}

func (a *uxApp) settle() {
	for i := 0; i < 6 && (len(a.pending) > 0 || len(a.held) > 0); i++ {
		a.collect()
		a.deliver(func(tea.Msg) bool { return true })
	}
}

func (a *uxApp) view() string { return a.app.View() }

// uxFlow accumulates the steps of one scenario.
type uxFlow struct {
	b    strings.Builder
	w, h int
}

func (f *uxFlow) step(a *uxApp, title string) {
	view := a.view()
	lines := strings.Split(view, "\n")
	widest := 0
	for _, l := range lines {
		if w := lipgloss.Width(l); w > widest {
			widest = w
		}
	}
	fmt.Fprintf(&f.b, "### %s\nframe: lines %d/%d | widest %d/%d | held-completions %d | pending-cmds %d\n--- view ---\n",
		title, len(lines), f.h, widest, f.w, len(a.held), len(a.pending))
	for _, l := range lines {
		fmt.Fprintf(&f.b, "%s\n", strings.TrimRight(l, " "))
	}
	f.b.WriteString("--- end ---\n\n")
}

func uxAppDir() string { return filepath.Join("screen", "testdata", "ux-before") }

func uxAppWitness(t *testing.T, name string, build func(w, h int) string) {
	t.Helper()
	render := func() string {
		var sb strings.Builder
		fmt.Fprintf(&sb, "# app-level flow: %s\n# generated by TestUXAppBaseline -update; CURRENT behaviour, not a target\n\n", name)
		for _, sz := range [][2]int{{80, 24}, {100, 30}, {200, 50}} {
			fmt.Fprintf(&sb, "## %dx%d profile=ascii\n", sz[0], sz[1])
			sb.WriteString(build(sz[0], sz[1]))
		}
		return strings.TrimRight(sb.String(), "\n") + "\n"
	}
	got := render()
	if render() != got {
		t.Fatalf("flow %s is not deterministic", name)
	}
	path := filepath.Join(uxAppDir(), "app-"+name+".txt")
	if uxAppUpdate() {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("missing witness %s: run `go test ./internal/tui -run TestUXAppBaseline -update`", path)
		return
	}
	if *uxAppCheck && string(want) != got {
		t.Errorf("witness %s differs from the current render (expected after T-1.1; refresh with -update)", path)
	}
}

// TestUXAppBaseline_ListHelpDelayed is the UX-01 flow, now a regression guard:
// open a list, open help before the fetch lands, let the result arrive while
// help is on top, then go back. Before T-1.1 the result went to help and the
// list stayed Loading until refreshed; now it is routed to the list's frame.
func TestUXAppBaseline_ListHelpDelayed(t *testing.T) {
	uxAppWitness(t, "list-help-delayed", func(w, h int) string {
		a := newUXApp(t, w, h)
		fl := &uxFlow{w: w, h: h}
		users := tui.RegistryByKey()["users"]
		ls := screen.NewListScreen(users)
		ls.SetFetcher(a.net.fetcher())
		a.send(tui.PushScreenMsg{Screen: ls})
		a.collect()
		fl.step(a, "1 list pushed; fetch ran, result held")
		a.key("?")
		a.collect()
		a.deliver(uxNav)
		fl.step(a, "2 help opened on top (result still held)")
		a.deliver(func(tea.Msg) bool { return true })
		fl.step(a, "3 list result delivered while help is the top screen")
		a.key("esc")
		a.settle()
		fl.step(a, "4 back on the list: the covered list received its rows (UX-01 fixed)")
		if v := a.view(); !strings.Contains(v, "user01") || strings.Contains(v, "Loading") {
			t.Errorf("UX-01 regressed: list lost its result while covered:\n%s", v)
		}
		a.key("r")
		a.settle()
		fl.step(a, "5 manual refresh (r) still works")
		if len(a.net.reqs) == 0 {
			t.Fatal("no fake request was made")
		}
		return fl.b.String()
	})
}

// TestUXAppBaseline_DashboardConfig is the other UX-01 flow: the dashboard
// fires ~20 fetches, c pushes the config screen, and the results land while it
// is on top. They are routed to the dashboard's frame, so it is populated on
// return. (T-1.1 also pauses the dashboard's refresh timer while covered; the
// timer is never run here, so that is covered by dashboard_test.go.)
func TestUXAppBaseline_DashboardConfig(t *testing.T) {
	uxAppWitness(t, "dashboard-config-delayed", func(w, h int) string {
		a := newUXApp(t, w, h)
		fl := &uxFlow{w: w, h: h}
		ds := screen.NewDashboardScreen()
		ds.SetFetcher(a.net.fetcher())
		a.send(tui.PushScreenMsg{Screen: ds})
		a.collect()
		fl.step(a, "1 dashboard pushed; fetches ran, results held")
		a.key("c")
		a.collect()
		a.deliver(uxNav)
		fl.step(a, "2 config screen opened over the dashboard (results still held)")
		a.deliver(func(tea.Msg) bool { return true })
		a.key("esc")
		a.settle()
		fl.step(a, "3 back on the dashboard: results delivered while covered are shown (UX-01 fixed)")
		if v := a.view(); !strings.Contains(v, "40") || strings.Contains(v, "loading...") {
			t.Errorf("UX-01 regressed: dashboard lost its results while covered:\n%s", v)
		}
		return fl.b.String()
	})
}
