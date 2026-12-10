package screen

// T-1.3 offline render/interaction harness.
//
// This file is test-only scaffolding for the TUI overhaul. It lets a test
// mount any screen inside the real tui.App, press keys, resize, hold and
// deliver asynchronous completions, and snapshot View() without a network, a
// keychain, a clipboard, an editor, or the developer's HOME.
//
// Harness API (later tasks reuse these names):
//
//	e := newUXEnv(t)                          // isolate process-global state
//	e.Net.On("GET", "/api/systemusers", uxV1Results(rows))
//	d := e.Mount(NewListScreen(entry), 100, 30) // Init + fake fetches + settle
//	d.Key("j", "enter"); d.Type("abc"); d.Resize(80, 24)
//	d.Collect(); d.Deliver(uxNavOnly); d.DeliverAll(); d.Settle()
//	d.View(); d.Frame() // raw App.View / what the terminal would show
//
// Nothing here runs a tea.Cmd unless Collect/Settle is called, so a test that
// wants to hold a completion simply does not deliver it yet.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
	"github.com/TheJumpCloud/jc-cli/internal/ask"
	"github.com/TheJumpCloud/jc-cli/internal/bundle"
	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/windows_mdm"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/spf13/viper"
)

// -update rewrites the stored witnesses; -ux-check compares against them.
// Without either flag the baseline test only proves determinism and that every
// witness file exists, so later migrations do not fail on purpose-changed UI.
var uxUpdateFlag = func() *bool {
	if flag.Lookup("update") != nil {
		return nil
	}
	return flag.Bool("update", false, "rewrite internal/tui/screen/testdata/ux-before witnesses")
}()

var uxCheckFlag = flag.Bool("ux-check", false, "compare rendered baseline witnesses with the stored ux-before files")

func uxUpdating() bool {
	if uxUpdateFlag != nil {
		return *uxUpdateFlag
	}
	f := flag.Lookup("update")
	return f != nil && f.Value.String() == "true"
}

// time.Local is process-global and read by every goroutine that calls
// time.Now().Local() or formats a time. Writing it from a test while a timer
// goroutine runs is a data race, so it is fixed once, before any test or
// goroutine of this package exists, and never touched again. The witnesses
// are zone-independent only if the zone is UTC.
func init() { time.Local = time.UTC }

// uxHost is the only host a fixture client may talk to. RFC 6761 reserves
// .invalid, so even a leaked URL cannot resolve.
const uxHost = "uxfake.invalid"

// ---------------------------------------------------------------------------
// Side-effect log
// ---------------------------------------------------------------------------

// uxLog records every observable side effect (fake HTTP, clipboard, editor,
// bookmark save, quit, flash, dropped timers) in one place.
type uxLog struct {
	mu      sync.Mutex
	entries []string
}

func (l *uxLog) Add(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, fmt.Sprintf(format, a...))
}

// Entries returns a sorted copy: fetches run concurrently, so call order is not
// stable, but the set is.
func (l *uxLog) Entries() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]string(nil), l.entries...)
	sort.Strings(out)
	return out
}

func (l *uxLog) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// ---------------------------------------------------------------------------
// Fake transport
// ---------------------------------------------------------------------------

// uxHandler answers one fake request.
type uxHandler func(r *http.Request, reqBody []byte) (status int, respBody string)

type uxRoute struct {
	method, path string
	h            uxHandler
}

// uxNet is an in-memory http.RoundTripper. There is no listener and no socket.
// Requests to any host but uxHost are refused and fail the test.
type uxNet struct {
	t      interface{ Errorf(string, ...any) }
	log    *uxLog
	mu     sync.Mutex
	routes []uxRoute
}

// On registers a handler for method+path (the query string is ignored).
func (n *uxNet) On(method, path string, h uxHandler) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.routes = append(n.routes, uxRoute{method, path, h})
}

func (n *uxNet) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != uxHost {
		n.log.Add("net REFUSED %s %s", req.Method, req.URL)
		n.t.Errorf("uxfixture: refused non-fake request %s %s", req.Method, req.URL)
		return nil, fmt.Errorf("uxfixture: refused non-fake host %q", req.URL.Host)
	}
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		_ = req.Body.Close()
	}
	n.mu.Lock()
	var h uxHandler
	for _, r := range n.routes {
		if r.method == req.Method && r.path == req.URL.Path {
			h = r.h
			break
		}
	}
	n.mu.Unlock()
	status, out := http.StatusNotFound, `{"message":"uxfixture: no route"}`
	if h != nil {
		n.log.Add("net %s %s", req.Method, req.URL.Path)
		status, out = h(req, body)
	} else {
		n.log.Add("net UNROUTED %s %s", req.Method, req.URL.Path)
	}
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(out)),
		Request:    req,
	}, nil
}

func (n *uxNet) client(base string) *api.Client {
	c := api.NewClientWithKey("ux-fake-key")
	c.HTTP = &http.Client{Transport: n, Timeout: 10 * time.Second}
	c.BaseURL = base
	return c
}

func (n *uxNet) V1() (*api.V1Client, error) {
	return &api.V1Client{Client: n.client("https://" + uxHost + "/api")}, nil
}

func (n *uxNet) V2() (*api.V2Client, error) {
	return &api.V2Client{Client: n.client("https://" + uxHost + "/api/v2")}, nil
}

func (n *uxNet) Insights() (*api.InsightsClient, error) {
	return &api.InsightsClient{Client: n.client("https://" + uxHost + "/insights/directory/v1")}, nil
}

// Fetcher returns a fresh fetcher (own cache) wired to the fake transport.
func (n *uxNet) Fetcher() *fetch.Fetcher {
	return &fetch.Fetcher{Cache: fetch.NewCache(), NewV1Client: n.V1, NewV2Client: n.V2, NewInsights: n.Insights}
}

func uxJSON(body string) uxHandler {
	return func(*http.Request, []byte) (int, string) { return http.StatusOK, body }
}

func uxStatus(code int, body string) uxHandler {
	return func(*http.Request, []byte) (int, string) { return code, body }
}

// uxV1Results answers a V1 list ({results,totalCount}); a skip past the end is
// empty so pagination terminates.
func uxV1Results(rows []json.RawMessage) uxHandler {
	return func(r *http.Request, _ []byte) (int, string) {
		if r.URL.Query().Get("skip") != "" && r.URL.Query().Get("skip") != "0" {
			rows2, _ := json.Marshal(map[string]any{"results": []any{}, "totalCount": len(rows)})
			return http.StatusOK, string(rows2)
		}
		b, _ := json.Marshal(map[string]any{"results": rows, "totalCount": len(rows)})
		return http.StatusOK, string(b)
	}
}

// uxArray answers a V2 list (bare array).
func uxArray(rows []json.RawMessage) uxHandler {
	b, _ := json.Marshal(rows)
	return uxJSON(string(b))
}

// ---------------------------------------------------------------------------
// Environment isolation
// ---------------------------------------------------------------------------

// uxEnv owns every piece of process-global state a screen test can touch and
// restores it on cleanup.
type uxEnv struct {
	t   *testing.T
	Net *uxNet
	Log *uxLog
	Dir string // temp HOME

	timers sync.WaitGroup // timer commands the driver stopped waiting for

	// Effects the harness fakes out, for assertions.
	Clipboard []string
	Bookmarks []string
}

func uxSwap[T any](t *testing.T, ptr *T, v T) {
	t.Helper()
	old := *ptr
	*ptr = v
	t.Cleanup(func() { *ptr = old })
}

// newUXEnv isolates the process: temp HOME/config, no credentials, an
// ASCII colour profile, a fixed locale and zone, and fakes for every
// package-level seam that would reach the clipboard, an editor, the config
// file or an API.
func newUXEnv(t *testing.T) *uxEnv {
	t.Helper()
	dir := t.TempDir()
	e := &uxEnv{t: t, Dir: dir, Log: &uxLog{}}
	e.Net = &uxNet{t: t, log: e.Log}
	// A timer command cannot be cancelled; it ends when its duration passes.
	// Wait for them so no goroutine outlives the test that started it.
	t.Cleanup(e.timers.Wait)

	for k, v := range map[string]string{
		"HOME": dir, "USERPROFILE": dir, "XDG_CONFIG_HOME": dir + "/.config", "XDG_CACHE_HOME": dir + "/.cache",
		"APPDATA": dir, "NO_COLOR": "1", "TZ": "UTC", "LC_ALL": "en_US.UTF-8", "LANG": "en_US.UTF-8",
		"RUNEWIDTH_EASTASIAN": "0", "TERM": "xterm-256color", "COLORTERM": "",
		"EDITOR": "/nonexistent-ux-editor", "VISUAL": "",
		"JC_API_KEY": "", "JC_ORG_ID": "", "JC_PROFILE": "", "JC_REGION": "", "JC_CLIENT_ID": "", "JC_CLIENT_SECRET": "",
		"JC_API_BASE_URL":      "https://" + uxHost + "/api",
		"JC_API_V2_BASE_URL":   "https://" + uxHost + "/api/v2",
		"JC_INSIGHTS_BASE_URL": "https://" + uxHost + "/insights/directory/v1",
		"JC_OAUTH_TOKEN_URL":   "https://" + uxHost + "/oauth/token",
		"JC_NO_UPDATE_CHECK":   "1",
	} {
		t.Setenv(k, v)
	}
	viper.Reset()
	t.Cleanup(viper.Reset)

	prof := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(prof) })

	uxSwap(t, &clipboardWriteFunc, func(s string) error {
		e.Clipboard = append(e.Clipboard, s)
		e.Log.Add("clipboard %q", s)
		return nil
	})
	uxSwap(t, &bookmarkLoader, func() []string { return nil })
	uxSwap(t, &bookmarkSaver, func(keys []string) error {
		e.Bookmarks = append([]string(nil), keys...)
		e.Log.Add("bookmark-save %v", keys)
		return nil
	})
	editor := func(name string) func(string) tea.Cmd {
		return func(path string) tea.Cmd {
			e.Log.Add("editor %s launch", name)
			return nil
		}
	}
	uxSwap(t, &execEditor, editor("recipe"))
	uxSwap(t, &applePolicyAuthorEditor, editor("apple-policy"))
	uxSwap(t, &wfAuthorEditor, editor("workflow"))
	uxSwap(t, &teaProgramSend, func(msg tea.Msg) { e.Log.Add("program-send %T", msg) })
	uxSwap(t, &newAskClientFunc, func() (ask.Client, error) {
		e.Log.Add("ask-client refused")
		return nil, errors.New("uxfixture: no LLM client")
	})
	uxSwap(t, &RecipeDispatcher, recipe.CommandDispatcher(func(args []string) (string, error) {
		e.Log.Add("recipe-dispatch %v", args)
		return "", errors.New("uxfixture: recipe dispatcher is a fake")
	}))

	uxSwap(t, &newV1ClientForMFAOverview, e.Net.V1)
	uxSwap(t, &newV1ClientForPasswordPolicy, e.Net.V1)
	for _, p := range []*func() (*api.V2Client, error){
		&newV2ClientForAuthoring, &newV2ClientForMDMPolicies, &newV2ClientForBundles,
		&newV2ClientForDeviceSettings, &newV2ClientForDirectories, &newV2ClientForPasswordPolicy,
		&newV2ClientForPatchPolicies, &newV2ClientForWindowsMDM, &newV2ClientForWorkflowAuthoring,
	} {
		uxSwap(t, p, e.Net.V2)
	}
	uxSwap(t, &windowsEditCatalogLoader, func() *windows_mdm.Catalog { return nil })

	bdir := dir + "/bundles"
	uxSwap(t, &bundle.BundlesDir, func() string { return bdir })

	// The injected recipe/CSP loaders default to disk or network; fixtures
	// that need them install their own.
	uxSwap(t, &recipeLoader, func() ([]*recipe.Recipe, error) { return nil, nil })
	uxSwap(t, &builtInLoader, func() ([]*recipe.Recipe, error) { return nil, nil })
	uxSwap(t, &windowsCSPCatalogLoader, func() ([]windows_mdm.Setting, string, error) {
		return nil, "", errors.New("uxfixture: CSP catalog not installed for this state")
	})
	return e
}

// norm replaces machine-specific text (the temp dir) so witnesses are stable.
func (e *uxEnv) norm(s string) string {
	s = uxNowRe.ReplaceAllString(s, "XXXX-XX-XXTXX:XX:XXZ")
	s = uxNowCutRe.ReplaceAllString(s, "XXXX-XX-XXTXX:~")
	return uxStampRe.ReplaceAllString(strings.ReplaceAll(s, e.Dir, "$TMP"), "<stamp>")
}

// uxNowRe matches whole-second UTC timestamps. Only fixtures derived from the
// wall clock (device lastContact, which the dashboard buckets by age) produce
// them; the replacement keeps the width.
var uxNowRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`)

// uxNowCutRe matches the same timestamps after a table column cut them at
// "T12:~"; without it the witnesses change with the date and the hour.
var uxNowCutRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:~`)

// uxStampRe matches the YYYYMMDD-HHMMSS suffix of exported file names.
var uxStampRe = regexp.MustCompile(`\d{8}-\d{6}`)

// injectFetcher gives a screen the fake fetcher; screens without SetFetcher
// take their client from the package seams installed above.
func (e *uxEnv) injectFetcher(s any) {
	if f, ok := s.(interface{ SetFetcher(*fetch.Fetcher) }); ok {
		f.SetFetcher(e.Net.Fetcher())
	}
}

// Mount puts root on a fresh App, sizes it, and settles Init against the fake
// transport.
func (e *uxEnv) Mount(root tui.Screen, w, h int) *uxDriver {
	e.injectFetcher(root)
	d := newUXDriver(e, root, w, h)
	d.Settle()
	return d
}

// ---------------------------------------------------------------------------
// Driver
// ---------------------------------------------------------------------------

// uxDriver feeds keys, resizes and completions into a real tui.App.
type uxDriver struct {
	t       *testing.T
	env     *uxEnv
	app     *tui.App
	w, h    int
	pending []tea.Cmd // returned by Init/Update, not yet executed
	held    []tea.Msg // executed, not yet delivered
	quit    bool
}

func newUXDriver(e *uxEnv, root tui.Screen, w, h int) *uxDriver {
	app := tui.NewApp(root)
	app.NewHelpScreen = func() tui.Screen { return NewHelpScreen() }
	d := &uxDriver{t: e.t, env: e, app: app}
	d.add(app.Init())
	d.Resize(w, h)
	return d
}

func (d *uxDriver) add(cmd tea.Cmd) {
	if cmd != nil {
		d.pending = append(d.pending, cmd)
	}
}

// Resize delivers a WindowSizeMsg.
func (d *uxDriver) Resize(w, h int) {
	d.w, d.h = w, h
	d.Send(tea.WindowSizeMsg{Width: w, Height: h})
}

// Send feeds one message to the App. Returned commands queue as pending.
func (d *uxDriver) Send(msg tea.Msg) {
	inner, _ := uxUnwrap(msg)
	if s, ok := uxScreenOf(inner); ok {
		d.env.injectFetcher(s)
	}
	if f, ok := inner.(tui.FlashMsg); ok {
		d.env.Log.Add("flash %q", d.env.norm(f.Text))
		// Drop the clear timer: it is a 2s sleep, not data.
		_, _ = d.app.Update(msg)
		return
	}
	_, cmd := d.app.Update(msg)
	d.add(cmd)
}

// Key presses keys by name: "enter", "esc", "tab", "up", "ctrl+s", "G", ...
func (d *uxDriver) Key(names ...string) {
	for _, n := range names {
		d.Send(uxKeyMsg(d.t, n))
	}
}

// Type enters text one rune at a time.
func (d *uxDriver) Type(s string) {
	for _, r := range s {
		d.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// Pending reports how many commands are queued and unexecuted.
func (d *uxDriver) Pending() int { return len(d.pending) }

// Held returns executed-but-undelivered messages (delayed completions).
func (d *uxDriver) Held() []tea.Msg { return append([]tea.Msg(nil), d.held...) }

// Drop discards pending and held work without running or delivering it.
func (d *uxDriver) Drop() { d.pending, d.held = nil, nil }

const uxCmdDeadline = 1500 * time.Millisecond

// Collect executes every pending command (batches expanded) against the fake
// transport and moves the results to held, in command order. App wraps every
// command a screen returns, so a timer cannot be told apart by its closure:
// a command still running after a short probe is classified by its goroutine
// stack, and a timer is recorded and left to expire on its own. Anything else
// that has not finished by the deadline is abandoned and logged.
func (d *uxDriver) Collect() {
	cmds := d.pending
	d.pending = nil
	for round := 0; len(cmds) > 0 && round < 8; round++ {
		msgs := d.run(cmds)
		cmds = nil
		for _, m := range msgs {
			if kids, ok := uxChildren(m); ok {
				cmds = append(cmds, kids...)
				continue
			}
			inner, _ := uxUnwrap(m)
			if why := uxDropReason(inner); why != "" {
				if why == "cursor.blinkCanceled" {
					// A cancelled blink returns at once; whether the probe
					// caught it asleep or already done must not show.
					d.env.Log.Add("timer not run: cursor.(*Model).BlinkCmd.func1")
				} else {
					d.env.Log.Add("dropped %s", why)
				}
				// A dropped member of a command group must still be counted,
				// or the group's queued navigation would never run.
				if rel, ok := uxRelease(m); ok {
					d.held = append(d.held, rel)
				}
				continue
			}
			if _, ok := inner.(tea.QuitMsg); ok {
				d.quit = true
				d.env.Log.Add("quit")
				continue
			}
			d.held = append(d.held, m)
		}
	}
}

// uxCall is one running command.
type uxCall struct {
	done chan uxResult
	gid  atomic.Int64 // goroutine id, set before the command starts
}

type uxResult struct {
	msg   tea.Msg
	panic any
}

// uxProbe is how often running commands are re-examined. It must stay far
// below the shortest timer (the 100ms spinner tick), or a stalled harness
// would see the timer fire and log a drop instead of a skipped timer.
const uxProbe = time.Millisecond

func (d *uxDriver) run(cmds []tea.Cmd) []tea.Msg {
	calls := make([]*uxCall, len(cmds))
	for i, c := range cmds {
		call := &uxCall{done: make(chan uxResult, 1)}
		calls[i] = call
		go func(c tea.Cmd) {
			defer func() {
				if r := recover(); r != nil {
					call.done <- uxResult{panic: r}
				}
			}()
			call.gid.Store(uxGoroutineID())
			call.done <- uxResult{msg: c()}
		}(c)
	}
	results := make([]tea.Msg, len(cmds))
	live := make(map[int]bool, len(cmds))
	for i := range calls {
		live[i] = true
	}
	deadline := time.Now().Add(uxCmdDeadline)
	for len(live) > 0 {
		for i := range live {
			select {
			case r := <-calls[i].done:
				delete(live, i)
				if r.panic != nil {
					d.t.Errorf("uxfixture: command panicked: %v", r.panic)
				} else {
					results[i] = r.msg
				}
			default:
			}
		}
		if len(live) == 0 {
			break
		}
		time.Sleep(uxProbe)
		stacks := uxStacks()
		for _, i := range uxSorted(live) {
			// A timer is not data: running it would only stall the harness.
			// Recorded, never delivered; the goroutine ends when it fires.
			if name := uxTimerFrame(stacks[calls[i].gid.Load()]); name != "" {
				d.env.Log.Add("timer not run: %s", name)
				d.env.timers.Add(1)
				go func(c *uxCall) { <-c.done; d.env.timers.Done() }(calls[i])
				delete(live, i)
			}
		}
		if len(live) > 0 && time.Now().After(deadline) {
			for _, i := range uxSorted(live) {
				d.env.Log.Add("abandoned command #%d (no result within %s: blocked I/O)", i, uxCmdDeadline)
			}
			break
		}
	}
	out := make([]tea.Msg, 0, len(cmds))
	for _, m := range results {
		if m != nil {
			out = append(out, m)
		}
	}
	return out
}

func uxSorted(set map[int]bool) []int {
	keys := make([]int, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

// uxGoroutineID reads the calling goroutine's id from its stack header.
func uxGoroutineID() int64 {
	var buf [64]byte
	var id int64
	_, _ = fmt.Sscanf(string(buf[:runtime.Stack(buf[:], false)]), "goroutine %d ", &id)
	return id
}

// uxStacks returns every goroutine's stack text keyed by goroutine id.
func uxStacks() map[int64]string {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	out := map[int64]string{}
	for _, block := range strings.Split(string(buf), "\n\n") {
		var id int64
		if _, err := fmt.Sscanf(block, "goroutine %d ", &id); err == nil {
			out[id] = block
		}
	}
	return out
}

// uxTimerFrame returns the innermost timer frame on a stack (a tea.Tick,
// tea.Every or cursor-blink closure), shortened to "pkg.Func.funcN", or "".
func uxTimerFrame(stack string) string {
	for _, line := range strings.Split(stack, "\n") {
		if strings.HasPrefix(line, "\t") || !strings.Contains(line, "(") {
			continue
		}
		n := line[:strings.LastIndex(line, "(")] // drop the argument list
		for _, marker := range []string{"bubbletea.Tick.", "bubbletea.Every.", "/cursor."} {
			if strings.Contains(n, marker) {
				return n[strings.LastIndex(n, "/")+1:]
			}
		}
	}
	return ""
}

// uxUnwrap strips the frame-scope envelopes tui.App puts on command results
// (routedMsg, groupMsg). They are unexported and the package offers no way to
// open them, so their msg field is read through reflect. A renamed envelope
// degrades to "unrecognised message", not to a silent skip.
func uxUnwrap(m tea.Msg) (tea.Msg, bool) {
	wrapped := false
	for {
		v := reflect.ValueOf(m)
		if v.Kind() != reflect.Struct {
			return m, wrapped
		}
		if n := v.Type().String(); n != "tui.routedMsg" && n != "tui.groupMsg" {
			return m, wrapped
		}
		p := reflect.New(v.Type()).Elem()
		p.Set(v)
		f := p.FieldByName("msg")
		m = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface()
		wrapped = true
	}
}

// uxRelease returns a copy of a groupMsg whose payload is empty: delivering it
// counts the member as finished without handing the screen a timer message.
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

// uxChildren expands tea.BatchMsg and tea.sequenceMsg (both []tea.Cmd).
func uxChildren(m tea.Msg) ([]tea.Cmd, bool) {
	v := reflect.ValueOf(m)
	if v.Kind() != reflect.Slice || v.Type().Elem() != reflect.TypeOf((tea.Cmd)(nil)) {
		return nil, false
	}
	kids := make([]tea.Cmd, 0, v.Len())
	for i := 0; i < v.Len(); i++ {
		if c, ok := v.Index(i).Interface().(tea.Cmd); ok && c != nil {
			kids = append(kids, c)
		}
	}
	return kids, true
}

// uxDropReason names messages that are clock- or terminal-driven rather than
// data. Delivering them would start the next timer and never settle.
func uxDropReason(m tea.Msg) string {
	name := fmt.Sprintf("%T", m)
	switch {
	case strings.HasPrefix(name, "spinner."), strings.HasPrefix(name, "cursor."):
		return name
	case strings.HasPrefix(name, "tea.") && name != "tea.KeyMsg" && name != "tea.WindowSizeMsg":
		if _, ok := m.(tea.QuitMsg); ok {
			return ""
		}
		return name
	}
	return ""
}

// uxScreenOf finds the Screen carried by a push/replace message without
// importing its concrete shape, so a renamed navigation message degrades to
// "no fetcher injected" instead of a compile error.
func uxScreenOf(msg tea.Msg) (tui.Screen, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Struct {
		return nil, false
	}
	n := v.Type().Name()
	if n != "PushScreenMsg" && n != "ReplaceScreenMsg" {
		return nil, false
	}
	f := v.FieldByName("Screen")
	if !f.IsValid() || f.IsNil() {
		return nil, false
	}
	s, ok := f.Interface().(tui.Screen)
	return s, ok
}

// Deliver feeds held messages accepted by pred to the App, in order, and keeps
// the rest held. It returns how many were delivered.
func (d *uxDriver) Deliver(pred func(tea.Msg) bool) int {
	held := d.held
	d.held = nil
	n := 0
	for _, m := range held {
		if pred != nil && !pred(m) {
			d.held = append(d.held, m)
			continue
		}
		n++
		d.Send(m)
	}
	return n
}

// DeliverAll delivers everything held.
func (d *uxDriver) DeliverAll() int { return d.Deliver(nil) }

// Settle runs Collect then DeliverAll until no work remains.
func (d *uxDriver) Settle() {
	for i := 0; i < 8 && (len(d.pending) > 0 || len(d.held) > 0); i++ {
		d.Collect()
		d.DeliverAll()
	}
}

// uxNavOnly accepts only navigation messages (push/pop/replace), so a test can
// let the stack change while data completions stay held.
func uxNavOnly(m tea.Msg) bool {
	m, _ = uxUnwrap(m)
	switch fmt.Sprintf("%T", m) {
	case "tui.PushScreenMsg", "tui.PopScreenMsg", "tui.ReplaceScreenMsg":
		return true
	}
	return false
}

// uxIsData accepts fetch results and other non-navigation messages.
func uxIsData(m tea.Msg) bool { return !uxNavOnly(m) }

// View is the raw App.View().
func (d *uxDriver) View() string { return d.env.norm(d.app.View()) }

// Quit reports whether the App asked to quit.
func (d *uxDriver) Quit() bool { return d.quit }

// ---------------------------------------------------------------------------
// Key names
// ---------------------------------------------------------------------------

var uxNamedKeys = map[string]tea.KeyType{
	"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "shift+tab": tea.KeyShiftTab,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
	"backspace": tea.KeyBackspace, "delete": tea.KeyDelete, "space": tea.KeySpace,
}

func uxKeyMsg(t *testing.T, name string) tea.KeyMsg {
	t.Helper()
	if k, ok := uxNamedKeys[name]; ok {
		if k == tea.KeySpace {
			return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		}
		return tea.KeyMsg{Type: k}
	}
	if strings.HasPrefix(name, "ctrl+") && len(name) == 6 && name[5] >= 'a' && name[5] <= 'z' {
		return tea.KeyMsg{Type: tea.KeyType(name[5] - 'a' + 1)}
	}
	if r := []rune(name); len(r) == 1 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: r}
	}
	t.Fatalf("uxfixture: unknown key name %q", name)
	return tea.KeyMsg{}
}

// ---------------------------------------------------------------------------
// Frame analysis
// ---------------------------------------------------------------------------

// uxFrame is what a w x h terminal shows for a view, per Bubble Tea's
// standard renderer: only the last h lines survive, and each line is cut at w.
type uxFrame struct {
	W, H        int
	Lines       int      // lines in the raw view
	Widest      int      // widest raw line, cells
	Dropped     []string // raw lines scrolled off the top
	Cut         []string // "L<n>: tail" for each line cut at the right edge
	FooterLines int      // lines under the status-bar rule
	Visible     []string // lines as the terminal shows them
}

func (f uxFrame) Flags() []string {
	var fl []string
	if f.Lines > f.H {
		fl = append(fl, "OVERFLOW-H")
	}
	if f.Widest > f.W {
		fl = append(fl, "OVERFLOW-W")
	}
	if f.FooterLines > 1 {
		fl = append(fl, "FOOTER-WRAP")
	}
	return fl
}

func uxAnalyze(view string, w, h int) uxFrame {
	lines := strings.Split(view, "\n")
	f := uxFrame{W: w, H: h, Lines: len(lines), FooterLines: -1}
	for i, l := range lines {
		if cw := ansi.StringWidth(l); cw > f.Widest {
			f.Widest = cw
		}
		if t := strings.TrimSpace(ansi.Strip(l)); t != "" && strings.Trim(t, "─") == "" {
			f.FooterLines = len(lines) - 1 - i
		}
	}
	if f.FooterLines < 0 {
		f.FooterLines = 0
	}
	vis := lines
	if len(lines) > h {
		for _, l := range lines[:len(lines)-h] {
			f.Dropped = append(f.Dropped, strings.TrimSpace(ansi.Strip(l)))
		}
		vis = lines[len(lines)-h:]
	}
	first := len(lines) - len(vis)
	for i, l := range vis {
		if ansi.StringWidth(l) > w {
			tail := strings.TrimSpace(ansi.Strip(ansi.TruncateLeft(l, w, "")))
			f.Cut = append(f.Cut, fmt.Sprintf("L%d: %s", first+i+1, tail))
			l = ansi.Truncate(l, w, "")
		}
		f.Visible = append(f.Visible, l)
	}
	return f
}

// Frame analyses the current view at the driver's size.
func (d *uxDriver) Frame() uxFrame { return uxAnalyze(d.View(), d.w, d.h) }

// ---------------------------------------------------------------------------
// Hint probe
// ---------------------------------------------------------------------------

// uxFooter returns the text under the status-bar rule.
func uxFooter(view string) string {
	lines := strings.Split(ansi.Strip(view), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" && strings.Trim(t, "─") == "" {
			return strings.Join(lines[i+1:], " ")
		}
	}
	return ""
}

var uxArrowNames = map[string]string{"↑": "up", "↓": "down", "←": "left", "→": "right"}

// uxHintKeys extracts the key names of "key:action" hints from footer text.
// Parsing is by word, so a hint whose action wraps onto the next line still
// parses; words whose key part is not a key (e.g. a breadcrumb "Insights:")
// are skipped.
func uxHintKeys(footer string) []string {
	var keys []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(footer) {
		i := strings.Index(w[min(1, len(w)):], ":")
		if i < 0 {
			continue
		}
		spec := w[:i+min(1, len(w))]
		parts := strings.Split(spec, "/")
		if spec == "/" {
			parts = []string{"/"}
		}
		ok := true
		var names []string
		for _, p := range parts {
			if a, found := uxArrowNames[p]; found {
				p = a
			}
			if _, named := uxNamedKeys[p]; named || len([]rune(p)) == 1 || (strings.HasPrefix(p, "ctrl+") && len(p) == 6) {
				names = append(names, p)
			} else {
				ok = false
			}
		}
		if !ok {
			continue
		}
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				keys = append(keys, n)
			}
		}
	}
	return keys
}

// uxProbeResult records what pressing one advertised key did.
type uxProbeResult struct {
	Key     string
	Reacted bool
	Why     string
}

// uxProbeHints presses each footer-advertised key on a fresh build of the same
// state and reports whether anything observable changed (view, side effect,
// quit). It is a witness of phantom hints, not proof a handler is correct.
func uxProbeHints(e *uxEnv, build func(*uxEnv, int, int) *uxDriver, w, h int) []uxProbeResult {
	base := build(e, w, h)
	keys := uxHintKeys(uxFooter(base.View()))
	var out []uxProbeResult
	for _, k := range keys {
		d := build(e, w, h)
		before, logN := d.View(), e.Log.Len()
		d.Key(k)
		mid := d.View()
		d.Settle()
		after := d.View()
		r := uxProbeResult{Key: k}
		switch {
		case d.Quit():
			r.Reacted, r.Why = true, "quit"
		case mid != before || after != before:
			r.Reacted, r.Why = true, "view changed"
		case e.Log.Len() != logN:
			r.Reacted, r.Why = true, "side effect"
		default:
			r.Why = "no view change, no command result, no side effect"
		}
		out = append(out, r)
	}
	return out
}

// uxBuf is a tiny helper for building witness files.
type uxBuf struct{ bytes.Buffer }

func (b *uxBuf) f(format string, a ...any) { fmt.Fprintf(b, format, a...) }

var _ = os.Getenv

// uxNoErrors swallows the Errorf a refused request raises, for the test that
// proves the refusal.
type uxNoErrors struct{}

func (uxNoErrors) Errorf(string, ...any) {}

// ---------------------------------------------------------------------------
// Baseline states: representative current screens, captured as witnesses of
// present behaviour (including known defects), not as desired goldens. See
// testdata/ux-before/README.md.
// ---------------------------------------------------------------------------

// uxSizes are the terminal sizes every state is captured at.
var uxSizes = [][2]int{{80, 24}, {100, 30}, {200, 50}}

// uxState is one reproducible screen state.
type uxState struct {
	Name   string
	Note   string // what defect or behaviour this witnesses
	Ctors  string // constructors exercised
	Build  func(e *uxEnv, w, h int) *uxDriver
	Bottom []string // keys that move focus/scroll to the end; nil = no bottom variant
	Color  bool     // also capture a TrueColor render at 100x30
}

func uxRaw(format string, a ...any) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(format, a...))
}

// uxUsers builds n users. Row 3 has a long email and a CJK/emoji name, row 5 is
// suspended and locked, so width handling and state columns are exercised.
func uxUsers(n int) []json.RawMessage {
	rows := make([]json.RawMessage, 0, n)
	for i := 1; i <= n; i++ {
		first, last := fmt.Sprintf("First%02d", i), fmt.Sprintf("Last%02d", i)
		email := fmt.Sprintf("user%02d@example.com", i)
		switch i {
		case 3:
			first, last = "李小龍", "Bruce🥋"
			email = "a.very.long.mailbox.name.that.keeps.going+and-going@subdomain.department.example-corporation.example.com"
		}
		rows = append(rows, uxRaw(`{"_id":"5f1b2c3d4e5f6a7b8c%06x","username":"user%02d","email":%q,"firstname":%q,"lastname":%q,`+
			`"activated":%t,"suspended":%t,"account_locked":%t,"totp_enabled":%t,"department":"Engineering","state":"ACTIVATED",`+
			`"created":"2024-01-02T03:04:05.000Z","description":"Fixture user number %d","mfa":{"configured":%t,"exclusion":false}}`,
			i, i, email, first, last, i != 4, i == 5, i == 5, i%2 == 0, i, i%2 == 0))
	}
	return rows
}

func uxDevices(n int) []json.RawMessage {
	oses := []string{"Mac OS X", "Windows", "Ubuntu", "Windows", "Mac OS X"}
	ages := []string{"-30m", "-5h", "-72h", "-720h"}
	rows := make([]json.RawMessage, 0, n)
	for i := 1; i <= n; i++ {
		rows = append(rows, uxRaw(`{"_id":"6a1b2c3d4e5f6a7b8c%06x","displayName":"host-%02d","hostname":"host-%02d.corp.example.com","os":%q,`+
			`"osVersionDetail":{"version":"14.%d"},"lastContact":%q,"active":%t,"arch":"arm64","agentVersion":"2.1.%d"}`,
			i, i, i, oses[i%len(oses)], i%9, uxClockAgo(ages[i%len(ages)]), i%7 != 0, i))
	}
	return rows
}

// uxClockAgo formats an RFC 3339 time offset from now. Dashboard bucketing
// compares against the wall clock, so offsets sit far from every bucket edge.
func uxClockAgo(offset string) string {
	d, _ := time.ParseDuration(offset)
	return time.Now().UTC().Add(d).Format(time.RFC3339)
}

func uxEntry(t *testing.T, key string) tui.ResourceEntry {
	t.Helper()
	e, ok := tui.RegistryByKey()[key]
	if !ok {
		t.Fatalf("registry has no %q", key)
	}
	return e
}

// uxRoutes installs the shared tenant fixture.
func uxRoutes(e *uxEnv) {
	n := e.Net
	users, devices := uxUsers(60), uxDevices(24)
	n.On("GET", "/api/systemusers", uxV1Results(users))
	n.On("GET", "/api/systems", uxV1Results(devices))
	n.On("GET", "/api/commands", uxV1Results([]json.RawMessage{uxRaw(`{"_id":"c1","name":"restart"}`)}))
	n.On("GET", "/api/applications", uxV1Results([]json.RawMessage{uxRaw(`{"_id":"a1","name":"slack","displayLabel":"Slack"}`)}))
	for _, u := range users {
		var o struct {
			ID string `json:"_id"`
		}
		_ = json.Unmarshal(u, &o)
		n.On("GET", "/api/systemusers/"+o.ID, uxJSON(string(u)))
		n.On("GET", "/api/v2/users/"+o.ID+"/associations", uxArray(uxAssociations(25)))
		n.On("GET", "/api/v2/users/"+o.ID+"/memberof", uxArray(uxMemberOf(25)))
	}
	n.On("GET", "/api/systemusers/"+uxLongUserID, uxJSON(uxLongUser()))
	n.On("GET", "/api/v2/usergroups", uxArray(uxGroups("Group", 12)))
	n.On("GET", "/api/v2/systemgroups", uxArray(uxGroups("Fleet", 6)))
	n.On("GET", "/api/v2/policies", uxArray(uxPolicies()))
	for i := 1; i <= 5; i++ {
		n.On("GET", fmt.Sprintf("/api/v2/policies/p%d/policystatuses", i), uxArray([]json.RawMessage{
			uxRaw(`{"status":"applied"}`), uxRaw(`{"status":"applied"}`), uxRaw(`{"status":"pending"}`), uxRaw(`{"status":"failed"}`)}))
	}
	// Insights counts differ by service so the bar chart has shape; the day
	// counts are flat because the request times are wall-clock derived.
	n.On("POST", "/insights/directory/v1/events/count", func(_ *http.Request, body []byte) (int, string) {
		var q struct {
			Service []string `json:"service"`
		}
		_ = json.Unmarshal(body, &q)
		c := 1200
		if len(q.Service) == 1 {
			c = 100 * (len(q.Service[0]) + 1)
		}
		return http.StatusOK, fmt.Sprintf(`{"count":%d}`, c)
	})
}

// uxLongUserID names a user whose detail does not fit any terminal.
const uxLongUserID = "5f1b2c3d4e5f6a7b8cfffff0"

func uxLongUser() string {
	var keys, desc []string
	for i := 0; i < 8; i++ {
		keys = append(keys, fmt.Sprintf(`{"name":"laptop-%d","public_key":"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI%s user@host"}`, i, strings.Repeat("Qx7", 30)))
	}
	for i := 0; i < 30; i++ {
		desc = append(desc, fmt.Sprintf("Line %02d of a long free-text description", i))
	}
	b, _ := json.Marshal(strings.Join(desc, "\n"))
	return fmt.Sprintf(`{"_id":%q,"username":"longuser","email":"long@example.com","firstname":"Long","lastname":"User","activated":true,"suspended":false,"description":%s,"ssh_keys":[%s]}`,
		uxLongUserID, b, strings.Join(keys, ","))
}

func uxMemberOf(n int) []json.RawMessage {
	var rows []json.RawMessage
	for i := 1; i <= n; i++ {
		rows = append(rows, uxRaw(`{"to":{"type":"user_group","id":"5f1b2c3d4e5f6a7b8c%06x"}}`, i))
	}
	return rows
}

func uxGroups(prefix string, n int) []json.RawMessage {
	var rows []json.RawMessage
	for i := 1; i <= n; i++ {
		rows = append(rows, uxRaw(`{"id":"g%03d","name":"%s %02d","type":"user_group"}`, i, prefix, i))
	}
	return rows
}

func uxPolicies() []json.RawMessage {
	var rows []json.RawMessage
	for i := 1; i <= 5; i++ {
		rows = append(rows, uxRaw(`{"id":"p%d","name":"Policy %d","template":{"name":"password_complexity_darwin"}}`, i, i))
	}
	return rows
}

func uxAssociations(n int) []json.RawMessage {
	types := []string{"user_group", "application", "system", "system_group"}
	var rows []json.RawMessage
	for i := 1; i <= n; i++ {
		rows = append(rows, uxRaw(`{"to":{"type":%q,"id":"5f1b2c3d4e5f6a7b8c%06x"}}`, types[i%len(types)], i))
	}
	return rows
}

func uxMountList(key string) func(*uxEnv, int, int) *uxDriver {
	return func(e *uxEnv, w, h int) *uxDriver {
		uxRoutes(e)
		return uxNested(e, w, h, NewListScreen(uxEntry(e.t, key)), true)
	}
}

func uxPatchList(e *uxEnv, w, h int) *uxDriver {
	var rows []json.RawMessage
	for i := 1; i <= 30; i++ {
		rows = append(rows, uxRaw(`{"id":"pp-%02d","name":"OS update policy %02d","template":{"name":"system_updates_windows"}}`, i, i))
	}
	e.Net.On("GET", "/api/v2/policies", uxArray(rows))
	e.Net.On("GET", "/api/v2/policies/pp-01", uxJSON(`{"id":"pp-01","name":"OS update policy 01","template":{"name":"system_updates_windows"},"values":[{"configFieldName":"AUTO_UPDATE","value":true}]}`))
	return uxOnHome(e, w, h, NewPatchPoliciesListScreen())
}

func uxMountDetail(e *uxEnv, w, h int) *uxDriver {
	uxRoutes(e)
	return uxNested(e, w, h, NewDetailScreen(uxEntry(e.t, "users"), "5f1b2c3d4e5f6a7b8c000003", "user03"), true)
}

// uxFrom builds a state by mounting home and pushing a screen on it, so the
// footer shows the real nested-screen breadcrumb.
func uxOnHome(e *uxEnv, w, h int, s tui.Screen) *uxDriver {
	return uxNested(e, w, h, s, true)
}

// uxNested mounts home, pushes s on it (as the real app always does) and
// either settles its Init or only executes it, leaving completions held.
// Routes a state registered first win over the shared tenant fixture.
func uxNested(e *uxEnv, w, h int, s tui.Screen, settle bool) *uxDriver {
	uxRoutes(e)
	d := e.Mount(NewHomeScreen(tui.BuildRegistry()), w, h)
	d.Send(tui.PushScreenMsg{Screen: s})
	if settle {
		d.Settle()
	} else {
		d.Collect()
	}
	return d
}

func uxManyKeys(key string, n int) []string {
	ks := make([]string, n)
	for i := range ks {
		ks[i] = key
	}
	return ks
}

func uxCSPSettings() []windows_mdm.Setting {
	areas := []string{"Camera", "DeviceLock", "BitLocker", "Defender", "Browser"}
	var out []windows_mdm.Setting
	for i := 0; i < 80; i++ {
		a := areas[i%len(areas)]
		out = append(out, windows_mdm.Setting{
			Area: a, Name: fmt.Sprintf("Setting%02d", i), URI: fmt.Sprintf("./Device/Vendor/MSFT/Policy/Config/%s/Setting%02d", a, i),
			Scope: "device", Format: "int", Description: fmt.Sprintf("Controls fixture setting %d in the %s area. It is deliberately long enough that a one line preview has to cut it somewhere.", i, a),
			DefaultValue:  "0",
			AllowedValues: &windows_mdm.AllowedValues{Type: "ENUM", Enum: []windows_mdm.EnumValue{{Value: "0", Description: "Off."}, {Value: "1", Description: "On."}}},
		})
	}
	return out
}

func uxRecipes() []*recipe.Recipe {
	return []*recipe.Recipe{
		{Name: "security-audit", Description: "Scan recent auth failures", Tags: []string{"security"},
			Steps: []recipe.Step{{Name: "list failures", Command: "insights query --service sso"}}},
		{Name: "onboard-user", Description: "Create a new user and add them to the onboarding group with a deliberately long description that must be cut",
			Tags:       []string{"users", "lifecycle"},
			Parameters: []recipe.Parameter{{Name: "username", Description: "Login name", Required: true}, {Name: "email", Description: "Primary email", Required: true}, {Name: "department", Description: "Dept", Default: "Engineering"}},
			Steps: []recipe.Step{
				{Name: "create", Command: "users create --username {{ .username }} --email {{ .email }}"},
				{Name: "group", Command: "groups user add-member Onboarding {{ .username }}"},
			}},
	}
}

func uxAppleBuild(t *testing.T) (apple_mdm.Payload, bool) {
	cat, err := apple_mdm.Default()
	if err != nil {
		t.Fatalf("apple catalog: %v", err)
	}
	if p, ok := cat.ByType("com.apple.wifi.managed"); ok {
		return p, true
	}
	all := cat.All()
	if len(all) == 0 {
		return apple_mdm.Payload{}, false
	}
	return all[0], true
}

func uxBundle(t *testing.T) *bundle.Bundle {
	bs, err := bundle.LoadAll()
	if err != nil || len(bs) == 0 {
		t.Fatalf("bundles: %v (%d)", err, len(bs))
	}
	return bs[0]
}

// uxStates lists every captured state. Names are file stems.
func uxStates() []uxState {
	return []uxState{
		// ---- generic screens ----
		{Name: "home", Note: "two columns start at 90 cols; footer wraps below ~120", Ctors: "NewHomeScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				return e.Mount(NewHomeScreen(tui.BuildRegistry()), w, h)
			},
			Bottom: []string{"G"}, Color: true},
		{Name: "home-filter", Note: "typing in the home filter; single-column flat list", Ctors: "NewHomeScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				d := e.Mount(NewHomeScreen(tui.BuildRegistry()), w, h)
				d.Key("/")
				d.Type("po")
				return d
			}},
		{Name: "submenu", Note: "sub-menu pushed from home", Ctors: "NewSubMenuScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				for _, en := range tui.BuildRegistry() {
					if len(en.SubMenu) > 0 {
						return uxOnHome(e, w, h, NewSubMenuScreen(en.DisplayName, en.SubMenu))
					}
				}
				e.t.Fatal("no sub-menu entry")
				return nil
			}, Bottom: []string{"G", "j", "j", "j", "j", "j", "j"}},
		{Name: "table-picker", Note: "system-insights table chooser", Ctors: "NewTablePickerScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewTablePickerScreen(uxEntry(e.t, "system-insights"), tui.SystemInsightsTables))
			}, Bottom: uxManyKeys("j", 80)},
		{Name: "insights-form", Note: "Directory Insights query form (text entry)", Ctors: "NewInsightsFormScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewInsightsFormScreen(uxEntry(e.t, "insights")))
			}, Bottom: []string{"up"}},
		{Name: "dashboard-loading", Note: "dashboard before any fetch result lands (20 fetches in flight)", Ctors: "NewDashboardScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				// Fetches run against the fake net but stay undelivered.
				return uxNested(e, w, h, NewDashboardScreen(), false)
			}},
		{Name: "dashboard", Note: "dashboard fully loaded; sparkline weekday labels are normalised", Ctors: "NewDashboardScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				return uxNested(e, w, h, NewDashboardScreen(), true)
			}, Bottom: uxManyKeys("tab", 8), Color: true},
		{Name: "dashboard-config", Note: "dashboard widget toggles pushed with c", Ctors: "NewDashboardConfigScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				d := uxNested(e, w, h, NewDashboardScreen(), true)
				d.Key("c")
				d.Settle()
				return d
			}, Bottom: uxManyKeys("j", 12)},
		{Name: "list-users", Note: "generic list, 60 rows, long email and CJK row; cursor top/bottom", Ctors: "NewListScreen",
			Build: uxMountList("users"), Bottom: []string{"G"}, Color: true},
		{Name: "list-users-allfields", Note: "all-fields column toggle overflows the width", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountList("users")(e, w, h)
				d.Key("a")
				return d
			}, Bottom: []string{"G"}},
		{Name: "list-users-loading", Note: "list before the fetch completes", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				return uxNested(e, w, h, NewListScreen(uxEntry(e.t, "users")), false)
			}},
		{Name: "list-users-error", Note: "list fetch fails (403)", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/systemusers", uxStatus(http.StatusForbidden, `{"message":"forbidden by fixture"}`))
				return uxNested(e, w, h, NewListScreen(uxEntry(e.t, "users")), true)
			}},
		{Name: "list-users-empty", Note: "list with zero rows", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/systemusers", uxV1Results(nil))
				return uxNested(e, w, h, NewListScreen(uxEntry(e.t, "users")), true)
			}},
		{Name: "list-users-404", Note: "a 404 is rendered as an empty list, not an error", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/systemusers", uxStatus(http.StatusNotFound, `{"message":"not found"}`))
				return uxNested(e, w, h, NewListScreen(uxEntry(e.t, "users")), true)
			}},
		{Name: "list-users-filter", Note: "filter bar open with text typed", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountList("users")(e, w, h)
				d.Key("/")
				d.Type("department:eq:Engineering")
				return d
			}, Bottom: []string{"G"}},
		{Name: "list-users-export", Note: "export prompt appended after the table", Ctors: "NewListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountList("users")(e, w, h)
				d.Key("e")
				return d
			}, Bottom: []string{"G"}},
		{Name: "list-devices", Note: "devices list", Ctors: "NewListScreen", Build: uxMountList("devices"), Bottom: []string{"G"}},
		{Name: "detail-user", Note: "detail fields viewport; cursor/scroll top and bottom", Ctors: "NewDetailScreen",
			Build: uxMountDetail, Bottom: uxManyKeys("down", 60), Color: true},
		{Name: "detail-user-allfields", Note: "detail with all fields", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountDetail(e, w, h)
				d.Key("a")
				return d
			}, Bottom: uxManyKeys("down", 60)},
		{Name: "detail-user-assoc", Note: "associations tab (table sized h-14, tab bar not counted)", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountDetail(e, w, h)
				d.Key("tab")
				d.Settle()
				return d
			}, Bottom: []string{"G"}},
		{Name: "detail-user-assoc-apps", Note: "associations tab, graph targets (l cycles the target type)", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountDetail(e, w, h)
				d.Key("tab")
				d.Settle()
				d.Key("l")
				d.Settle()
				return d
			}, Bottom: []string{"G"}},
		{Name: "detail-user-long", Note: "detail that exceeds every terminal height; viewport scroll top/bottom", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxNested(e, w, h, NewDetailScreen(uxEntry(e.t, "users"), uxLongUserID, "longuser"), true)
			}, Bottom: uxManyKeys("pgdown", 8)},
		{Name: "detail-user-delete", Note: "UX-02: delete confirmation is appended after a full-width viewport line", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountDetail(e, w, h)
				d.Key("d")
				return d
			}, Bottom: []string{"G"}},
		{Name: "detail-user-export", Note: "UX-02: export prompt is appended the same way", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountDetail(e, w, h)
				d.Key("e")
				return d
			}, Bottom: []string{"G"}},
		{Name: "detail-user-loading", Note: "detail before the fetch completes", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				return uxNested(e, w, h, NewDetailScreen(uxEntry(e.t, "users"), "5f1b2c3d4e5f6a7b8c000003", "user03"), false)
			}},
		{Name: "detail-user-error", Note: "detail fetch fails", Ctors: "NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/systemusers/5f1b2c3d4e5f6a7b8c000003", uxStatus(http.StatusInternalServerError, `{"message":"boom"}`))
				return uxNested(e, w, h, NewDetailScreen(uxEntry(e.t, "users"), "5f1b2c3d4e5f6a7b8c000003", "user03"), true)
			}},
		{Name: "detail-from-list", Note: "nested detail reached by Enter on a list (breadcrumb Home > Users > user)", Ctors: "NewListScreen,NewDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountList("users")(e, w, h)
				d.Key("enter")
				d.Settle()
				return d
			}, Bottom: uxManyKeys("down", 60)},
		{Name: "form-user-create", Note: "create form has no windowing; focus first/last field", Ctors: "NewFormScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewFormScreen(uxEntry(e.t, "users"), "create", nil))
			}, Bottom: []string{"up"}, Color: true},
		{Name: "form-user-edit", Note: "edit form reached with E from a detail screen", Ctors: "NewDetailScreen,NewFormScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountDetail(e, w, h)
				d.Key("E")
				d.Settle()
				return d
			}, Bottom: []string{"up"}},
		{Name: "help-from-list", Note: "UX-09: static, unscrollable help with a list underneath", Ctors: "NewHelpScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxMountList("users")(e, w, h)
				d.Key("?")
				d.Settle()
				return d
			}, Bottom: uxManyKeys("down", 100)},
		{Name: "help-from-home", Note: "help over home", Ctors: "NewHelpScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxRoutes(e)
				d := e.Mount(NewHomeScreen(tui.BuildRegistry()), w, h)
				d.Key("?")
				d.Settle()
				return d
			}, Bottom: uxManyKeys("down", 100)},
		{Name: "event-detail", Note: "Directory Insights event detail", Ctors: "NewEventDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				ev := `{"id":"evt1","timestamp":"2024-05-01T12:00:00Z","service":"sso","event_type":"sso_auth","success":true,"initiated_by":{"type":"user","username":"user03"},"client_ip":"203.0.113.9","useragent":{"name":"Chrome"},"application":{"id":"app1","display_label":"A very long application display label that goes past the width"},"extra":{"a":1,"b":[1,2,3,4,5,6,7,8,9,10],"c":{"d":"e","f":"g"}}}`
				return uxOnHome(e, w, h, NewEventDetailScreen(json.RawMessage(ev)))
			}, Bottom: uxManyKeys("down", 200)},
		{Name: "directories-list", Note: "unified directory list (no route: error state is the witness)", Ctors: "NewDirectoriesListScreen,NewDirectoryDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/v2/directories", uxArray([]json.RawMessage{
					uxRaw(`{"id":"d1","name":"Google Workspace","type":"g_suite"}`), uxRaw(`{"id":"d2","name":"Office 365","type":"office_365"}`)}))
				return uxOnHome(e, w, h, NewDirectoriesListScreen())
			}},
		{Name: "mfa-overview", Note: "MFA overview dashboard", Ctors: "NewMFAOverviewScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/organizations", uxJSON(`{"totalCount":1,"results":[{"id":"org-1"}]}`))
				e.Net.On("GET", "/api/organizations/org-1", uxJSON(`{"id":"org-1","settings":{"requireAdminMFA":true,"passwordPolicy":{"allowUnenrolledMFAPasswordReset":false}}}`))
				e.Net.On("GET", "/api/systemusers", uxV1Results(uxUsers(40)))
				return uxOnHome(e, w, h, NewMFAOverviewScreen())
			}, Bottom: uxManyKeys("j", 40)},
		{Name: "password-policy", Note: "password policy screen (org settings fixture)", Ctors: "NewPasswordPolicyScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/organizations", uxJSON(`{"totalCount":1,"results":[{"id":"org-1"}]}`))
				e.Net.On("GET", "/api/organizations/org-1", uxJSON(`{"id":"org-1","settings":{"passwordPolicy":{"minLength":8,"needsLowercase":true}}}`))
				return uxOnHome(e, w, h, NewPasswordPolicyScreen())
			}, Bottom: uxManyKeys("j", 20)},
		{Name: "device-settings", Note: "device settings (no routes: error state)", Ctors: "NewDeviceSettingsScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewDeviceSettingsScreen()) }},
		{Name: "patch-policies-list", Note: "patch management list", Ctors: "NewPatchPoliciesListScreen",
			Build: uxPatchList, Bottom: []string{"G"}},
		{Name: "patch-policy-detail", Note: "nested detail reached by Enter on the patch list", Ctors: "NewPatchPolicyDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxPatchList(e, w, h)
				d.Key("enter")
				d.Settle()
				return d
			}, Bottom: uxManyKeys("down", 30)},
		{Name: "directory-detail", Note: "nested detail reached by Enter on the directory list", Ctors: "NewDirectoryDetailScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				e.Net.On("GET", "/api/v2/directories", uxArray([]json.RawMessage{
					uxRaw(`{"id":"d1","name":"Google Workspace","type":"g_suite"}`), uxRaw(`{"id":"d2","name":"Office 365","type":"office_365"}`)}))
				d := uxOnHome(e, w, h, NewDirectoriesListScreen())
				d.Key("enter")
				d.Settle()
				return d
			}},
		{Name: "list-users-picker", Note: "a generic list taken over as a chooser (AsPicker); Enter answers the caller", Ctors: "NewListScreen(AsPicker)",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				l := NewListScreen(uxEntry(e.t, "users")).AsPicker(func(id, name string) tea.Cmd {
					e.Log.Add("picker chose %s %s", id, name)
					return func() tea.Msg { return tui.PopScreenMsg{} }
				})
				return uxNested(e, w, h, l, true)
			}, Bottom: []string{"G"}},

		// ---- domain screens ----
		{Name: "windows-policies-list", Note: "windows custom policy list (own list/filter/windowing logic)", Ctors: "NewWindowsMDMPoliciesListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				var rows []json.RawMessage
				for i := 1; i <= 40; i++ {
					rows = append(rows, uxRaw(`{"id":"pol-%02d","name":"Windows policy %02d with a name long enough to matter","template":{"name":"custom_oma_uri_mdm_windows"}}`, i, i))
				}
				e.Net.On("GET", "/api/v2/policies", uxArray(rows))
				return uxOnHome(e, w, h, NewWindowsMDMPoliciesListScreen())
			}, Bottom: []string{"G", "end"}, Color: true},
		{Name: "windows-csp-list", Note: "CSP catalog list, 80 settings", Ctors: "NewWindowsMDMCSPListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxSwap(e.t, &windowsCSPCatalogLoader, func() ([]windows_mdm.Setting, string, error) { return uxCSPSettings(), "fixture-snapshot", nil })
				return uxOnHome(e, w, h, NewWindowsMDMCSPListScreen())
			}, Bottom: []string{"G", "end"}},
		{Name: "windows-csp-list-filter", Note: "CSP list with filter text typed", Ctors: "NewWindowsMDMCSPListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				uxSwap(e.t, &windowsCSPCatalogLoader, func() ([]windows_mdm.Setting, string, error) { return uxCSPSettings(), "fixture-snapshot", nil })
				d := uxOnHome(e, w, h, NewWindowsMDMCSPListScreen())
				d.Key("/")
				d.Type("camera")
				return d
			}},
		{Name: "windows-csp-show", Note: "one CSP setting with its enum", Ctors: "NewWindowsMDMCSPShowScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewWindowsMDMCSPShowScreen(uxCSPSettings()[0], &windowsMDMDraft{}))
			}},
		{Name: "windows-registry-form", Note: "registry policy form", Ctors: "NewWindowsMDMRegistryFormScreen",
			Build:  func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewWindowsMDMRegistryFormScreen()) },
			Bottom: []string{"up"}},
		{Name: "windows-oma-uri-form", Note: "OMA-URI policy form with three drafted settings", Ctors: "NewWindowsMDMOMAURIFormScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				s := uxCSPSettings()
				draft := &windowsMDMDraft{}
				draft.add(s[0])
				draft.add(s[1])
				draft.add(s[2])
				return uxOnHome(e, w, h, NewWindowsMDMOMAURIFormScreen(draft))
			}, Bottom: []string{"up"}},
		{Name: "apple-payloads-list", Note: "Apple payload catalog (embedded)", Ctors: "NewAppleMDMPayloadsListScreen",
			Build:  func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewAppleMDMPayloadsListScreen()) },
			Bottom: []string{"G", "end"}, Color: true},
		{Name: "apple-payloads-list-filter", Note: "Apple payload list filtered", Ctors: "NewAppleMDMPayloadsListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxOnHome(e, w, h, NewAppleMDMPayloadsListScreen())
				d.Key("/")
				d.Type("wifi")
				return d
			}},
		{Name: "apple-payload-show", Note: "one Apple payload", Ctors: "NewAppleMDMPayloadsShowScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				p, _ := uxAppleBuild(e.t)
				return uxOnHome(e, w, h, NewAppleMDMPayloadsShowScreen(p))
			}, Bottom: uxManyKeys("down", 200)},
		{Name: "apple-payload-form", Note: "Apple payload value form", Ctors: "NewAppleMDMPayloadsFormScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				p, _ := uxAppleBuild(e.t)
				return uxOnHome(e, w, h, NewAppleMDMPayloadsFormScreen(p))
			}, Bottom: []string{"up"}},
		{Name: "apple-payload-authoring", Note: "Apple payload authoring (editor hand-off is faked)", Ctors: "NewAppleMDMPayloadsAuthoringScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				p, _ := uxAppleBuild(e.t)
				return uxOnHome(e, w, h, NewAppleMDMPayloadsAuthoringScreen(p))
			}},
		{Name: "apple-policies-list", Note: "Apple custom MDM policy list", Ctors: "NewAppleMDMPoliciesListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				var rows []json.RawMessage
				for i := 1; i <= 40; i++ {
					rows = append(rows, uxRaw(`{"id":"pol-%02d","name":"Apple policy %02d with a long descriptive name","template":{"name":"custom_mdm_profile_darwin"}}`, i, i))
				}
				e.Net.On("GET", "/api/v2/policies", uxArray(rows))
				return uxOnHome(e, w, h, NewAppleMDMPoliciesListScreen())
			}, Bottom: []string{"G", "end"}},
		{Name: "bundles-list", Note: "security baseline bundles (builtin)", Ctors: "NewBundlesListScreen",
			Build:  func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewBundlesListScreen()) },
			Bottom: []string{"G", "end", "j", "j", "j", "j"}},
		{Name: "bundle-detail", Note: "bundle detail", Ctors: "NewBundleDetailScreen",
			Build:  func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewBundleDetailScreen(uxBundle(e.t))) },
			Bottom: uxManyKeys("j", 60)},
		{Name: "bundle-apply-group", Note: "bundle apply: group prompt stage", Ctors: "NewBundleApplyScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewBundleApplyScreen(uxBundle(e.t))) }},
		{Name: "bundle-apply-plan-error", Note: "bundle apply: plan against an unrouted tenant", Ctors: "NewBundleApplyScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				d := uxOnHome(e, w, h, NewBundleApplyScreen(uxBundle(e.t)))
				d.Key("enter")
				d.Settle()
				return d
			}},
		{Name: "bundle-status-error", Note: "bundle status against an unrouted tenant", Ctors: "NewBundleStatusScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewBundleStatusScreen(uxBundle(e.t))) }},
		{Name: "recipe-list", Note: "recipe list with a long description", Ctors: "NewRecipeListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				all := uxRecipes()
				uxSwap(e.t, &recipeLoader, func() ([]*recipe.Recipe, error) { return all, nil })
				uxSwap(e.t, &builtInLoader, func() ([]*recipe.Recipe, error) { return all[:1], nil })
				return uxOnHome(e, w, h, NewRecipeListScreen())
			}, Bottom: []string{"G", "end", "j"}},
		{Name: "recipe-new-editor-handoff", Note: "n on the recipe list writes a starter file and hands off to the (faked) editor", Ctors: "NewRecipeListScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				all := uxRecipes()
				uxSwap(e.t, &recipeLoader, func() ([]*recipe.Recipe, error) { return all, nil })
				uxSwap(e.t, &builtInLoader, func() ([]*recipe.Recipe, error) { return all[:1], nil })
				d := uxOnHome(e, w, h, NewRecipeListScreen())
				d.Key("n")
				d.Settle()
				return d
			}},
		{Name: "recipe-param-form", Note: "recipe parameter form", Ctors: "NewRecipeParamFormScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewRecipeParamFormScreen(uxRecipes()[1]))
			}, Bottom: uxManyKeys("tab", 2)},
		{Name: "recipe-run-plan", Note: "recipe plan preview (plan mode never executes)", Ctors: "NewRecipeRunScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewRecipeRunScreen(uxRecipes()[1], map[string]string{"username": "alice", "email": "alice@example.com", "department": "Engineering"}, true))
			}, Bottom: []string{"G"}},
		{Name: "workflow-authoring-blank", Note: "blank workflow authoring scaffold (editor hand-off is faked)", Ctors: "NewBlankWorkflowAuthoringScreen",
			Build: func(e *uxEnv, w, h int) *uxDriver { return uxOnHome(e, w, h, NewBlankWorkflowAuthoringScreen()) }},
		{Name: "list-nested-ad-rules", Note: "parameterised list synthesised by the detail screen", Ctors: "NewListScreen(adTranslationRulesEntry)",
			Build: func(e *uxEnv, w, h int) *uxDriver {
				return uxOnHome(e, w, h, NewListScreen(adTranslationRulesEntry("ad-1", "corp.example.com")))
			}},
	}
}

// ---------------------------------------------------------------------------
// Capture
// ---------------------------------------------------------------------------

var uxWeekdayRe = regexp.MustCompile(`\b(Mo|Tu|We|Th|Fr|Sa|Su)\b`)

// uxNormalise removes clock-derived text: the dashboard sparkline labels
// are weekday initials of "today".
func uxNormalise(line string) string {
	if len(uxWeekdayRe.FindAllString(line, -1)) >= 5 {
		return uxWeekdayRe.ReplaceAllString(line, "Dd")
	}
	return line
}

func uxSection(b *uxBuf, e *uxEnv, d *uxDriver, w, h int, focus, profile string) uxFrame {
	f := uxAnalyze(d.View(), w, h)
	b.f("## %dx%d focus=%s profile=%s\n", w, h, focus, profile)
	b.f("frame: lines %d/%d | widest %d/%d | footer-lines %d | flags: %s\n",
		f.Lines, h, f.Widest, w, f.FooterLines, strings.Join(append(f.Flags(), "-"), " "))
	if len(f.Dropped) > 0 {
		b.f("dropped-top (%d): %s\n", len(f.Dropped), uxQuoteList(f.Dropped, 6))
	}
	if len(f.Cut) > 0 {
		b.f("cut-at-right (%d): %s\n", len(f.Cut), uxQuoteList(f.Cut, 6))
	}
	if r := d.Held(); len(r) > 0 {
		b.f("undelivered: %d\n", len(r))
	}
	b.f("--- frame ---\n")
	for _, l := range f.Visible {
		l = uxNormalise(l)
		if profile != "ascii" {
			l = strings.ReplaceAll(l, "\x1b", "␛")
		}
		b.f("%s\n", strings.TrimRight(l, " "))
	}
	b.f("--- end ---\n\n")
	return f
}

func uxQuoteList(items []string, max int) string {
	var out []string
	for i, it := range items {
		if i == max {
			out = append(out, fmt.Sprintf("... +%d more", len(items)-max))
			break
		}
		r := []rune(it)
		if len(r) > 70 {
			it = string(r[:70]) + "..."
		}
		out = append(out, fmt.Sprintf("%q", it))
	}
	return strings.Join(out, " | ")
}

// uxIndexRow is one line of INDEX.txt.
type uxIndexRow struct {
	State, Size, Focus, Profile string
	F                           uxFrame
}

// uxCapture renders one state at every size and focus, plus a hint probe at
// 200x50. It returns the witness file text and index rows.
func uxCapture(t *testing.T, st uxState) (string, []uxIndexRow) {
	e := newUXEnv(t)
	var b uxBuf
	var rows []uxIndexRow
	b.f("# state: %s\n# witnesses: %s\n# constructors: %s\n# generated by TestUXBaseline -update; a baseline of CURRENT behaviour, not a target\n\n", st.Name, st.Note, st.Ctors)

	for _, sz := range uxSizes {
		w, h := sz[0], sz[1]
		d := st.Build(e, w, h)
		f := uxSection(&b, e, d, w, h, "top", "ascii")
		rows = append(rows, uxIndexRow{st.Name, fmt.Sprintf("%dx%d", w, h), "top", "ascii", f})
		if len(st.Bottom) > 0 {
			d.Key(st.Bottom...)
			d.Settle()
			f := uxSection(&b, e, d, w, h, "bottom", "ascii")
			rows = append(rows, uxIndexRow{st.Name, fmt.Sprintf("%dx%d", w, h), "bottom", "ascii", f})
		}
	}
	if st.Color {
		lipgloss.SetColorProfile(termenv.TrueColor)
		d := st.Build(e, 100, 30)
		f := uxSection(&b, e, d, 100, 30, "top", "truecolor")
		rows = append(rows, uxIndexRow{st.Name, "100x30", "top", "truecolor", f})
		lipgloss.SetColorProfile(termenv.Ascii)
	}

	b.f("## hint-probe 200x50 (footer-advertised keys pressed on a fresh build)\n")
	probe := uxProbeHints(e, st.Build, 200, 50)
	if len(probe) == 0 {
		b.f("(no key:action hints parsed from the footer)\n")
	}
	for _, p := range probe {
		mark := "ok     "
		if !p.Reacted {
			mark = "PHANTOM"
		}
		b.f("%s %-10s %s\n", mark, p.Key, p.Why)
	}
	b.f("\n## side-effects (recorded fakes; none reached a real clipboard/editor/network)\n")
	counts := map[string]int{}
	var order []string
	for _, s := range e.Log.Entries() {
		if counts[s] == 0 {
			order = append(order, s)
		}
		counts[s]++
	}
	for _, s := range order {
		if counts[s] > 1 {
			b.f("%s [x%d]\n", s, counts[s])
		} else {
			b.f("%s\n", s)
		}
	}
	return b.String(), rows
}

func uxTestdataDir() string { return filepath.Join("testdata", "ux-before") }

// TestUXBaseline renders every state and checks determinism (each state is
// captured twice and must be byte-identical). With -update it rewrites the
// witnesses; with -ux-check it compares against them; otherwise it only
// requires that each witness file exists.
func TestUXBaseline(t *testing.T) {
	states := uxStates()
	seen := map[string]bool{}
	var index []uxIndexRow
	for _, st := range states {
		if seen[st.Name] {
			t.Fatalf("duplicate state %q", st.Name)
		}
		seen[st.Name] = true
		st := st
		t.Run(st.Name, func(t *testing.T) {
			got, rows := uxCapture(t, st)
			again, _ := uxCapture(t, st)
			if got != again {
				t.Fatalf("state %s is not deterministic:\n%s", st.Name, uxFirstDiff(got, again))
			}
			index = append(index, rows...)
			uxCheckFile(t, filepath.Join(uxTestdataDir(), st.Name+".txt"), got)
		})
	}
	if t.Failed() {
		return
	}
	uxCheckFile(t, filepath.Join(uxTestdataDir(), "INDEX.txt"), uxIndex(index))
	if uxUpdating() {
		uxPruneStale(t, seen)
	}
}

func uxIndex(rows []uxIndexRow) string {
	var b uxBuf
	b.f("# INDEX of ux-before witnesses (generated; see README.md for the defect catalogue)\n")
	b.f("# state                          size    focus   profile    lines/h  widest/w  footer  flags\n")
	for _, r := range rows {
		fl := strings.Join(r.F.Flags(), " ")
		if fl == "" {
			fl = "-"
		}
		b.f("%-32s %-7s %-7s %-10s %3d/%-3d  %3d/%-4d  %-6d  %s\n", r.State, r.Size, r.Focus, r.Profile,
			r.F.Lines, r.F.H, r.F.Widest, r.F.W, r.F.FooterLines, fl)
	}
	return b.String()
}

func uxCheckFile(t *testing.T, path, got string) {
	t.Helper()
	switch {
	case uxUpdating():
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	default:
		want, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("missing witness %s: run `go test ./internal/tui/screen -run TestUXBaseline -update`", path)
			return
		}
		if *uxCheckFlag && string(want) != got {
			t.Errorf("witness %s differs from the current render (expected after a migration; refresh with -update):\n%s", path, uxFirstDiff(string(want), got))
		}
	}
}

func uxPruneStale(t *testing.T, seen map[string]bool) {
	files, _ := filepath.Glob(filepath.Join(uxTestdataDir(), "*.txt"))
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".txt")
		if base == "INDEX" || strings.HasPrefix(base, "app-") || seen[base] {
			continue
		}
		_ = os.Remove(f)
	}
}

func uxFirstDiff(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return fmt.Sprintf("first difference at line %d:\n  stored/first: %q\n  current/second: %q", i+1, x, y)
		}
	}
	return "(identical)"
}

// TestUXHarnessIsolation proves the fixture fails closed: a real client
// cannot be built, a request to any other host is refused, and the faked side
// effects record instead of acting.
func TestUXHarnessIsolation(t *testing.T) {
	e := newUXEnv(t)
	uxRoutes(e)

	if c, err := newV1ClientForMFAOverview(); err != nil || c.BaseURL != "https://"+uxHost+"/api" {
		t.Fatalf("seam client should be the fake: %v", err)
	}
	if _, err := e.Net.Fetcher().NewV1Client(); err != nil {
		t.Fatal(err)
	}

	// An unrouted fake path 404s and is logged.
	c, _ := e.Net.V1()
	if _, err := c.Get(context.Background(), "/nothing-here"); err == nil {
		t.Fatal("unrouted path must fail")
	}
	found := false
	for _, s := range e.Log.Entries() {
		found = found || s == "net UNROUTED GET /api/nothing-here"
	}
	if !found {
		t.Fatalf("unrouted request not logged: %v", e.Log.Entries())
	}

	// A foreign host is refused (the sub-test T captures the Errorf).
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/x", nil)
	probe := &uxNet{t: uxNoErrors{}, log: &uxLog{}}
	if _, err := probe.RoundTrip(req); err == nil {
		t.Fatal("foreign host must be refused")
	}

	// Clipboard, bookmark and editor are faked.
	d := e.Mount(NewListScreen(uxEntry(t, "users")), 100, 30)
	d.Key("c")
	d.Settle()
	if len(e.Clipboard) != 1 {
		t.Fatalf("clipboard writes = %v, want one recorded copy", e.Clipboard)
	}
	home := e.Mount(NewHomeScreen(tui.BuildRegistry()), 100, 30)
	home.Key("b")
	home.Settle()
	if len(e.Bookmarks) != 1 {
		t.Fatalf("bookmark saves = %v", e.Bookmarks)
	}
	if os.Getenv("HOME") != e.Dir {
		t.Fatalf("HOME not isolated")
	}
}

// TestUXDelayedCompletion is the UX-01 guard at screen level: a list pushed,
// covered by help, completes while covered, and is revealed again. Before
// T-1.1 the rows were lost and the list stayed on its spinner; App now routes
// the result to the list's own frame, so the rows must be there.
func TestUXDelayedCompletion(t *testing.T) {
	e := newUXEnv(t)
	uxRoutes(e)
	s := NewListScreen(uxEntry(t, "users"))
	e.injectFetcher(s)
	d := newUXDriver(e, s, 100, 30)
	d.Collect() // the fetch runs; its result is held
	if n := len(d.Held()); n == 0 {
		t.Fatal("expected a held completion")
	}
	d.Key("?")
	d.Collect()
	d.Deliver(uxNavOnly) // help is on top now
	d.DeliverAll()       // the list result arrives while Help is the top screen
	d.Key("esc")
	d.Settle()
	view := d.View()
	if !strings.Contains(view, "user01") || strings.Contains(view, "Loading") {
		t.Fatalf("UX-01 regressed: rows lost to a covered completion, got:\n%s", view)
	}
}

// TestUXFetcherInjection guards the harness against T-1.1's message wrapping:
// a screen pushed by another screen arrives inside a scoped envelope, and the fake
// fetcher must still reach it (else it would try a real client).
func TestUXFetcherInjection(t *testing.T) {
	e := newUXEnv(t)
	uxRoutes(e)
	d := e.Mount(NewListScreen(uxEntry(t, "users")), 100, 30)
	d.Key("enter") // opens a DetailScreen: PushScreenMsg returned by the list
	d.Settle()
	for _, s := range e.Log.Entries() {
		if strings.HasPrefix(s, "net GET /api/systemusers/") {
			return
		}
	}
	t.Fatalf("detail screen pushed by the list never reached the fake transport: %v", e.Log.Entries())
}

// TestUXConstructorInventory pairs every exported New*Screen constructor in
// this package with the states that exercise it. Constructors added later are
// logged, not failed, so sibling tasks never break on an unlisted screen.
func TestUXConstructorInventory(t *testing.T) {
	covered := map[string]bool{}
	for _, st := range uxStates() {
		for _, c := range strings.Split(st.Ctors, ",") {
			covered[strings.TrimSpace(c)] = true
		}
	}
	// Reachable only mid-workflow; deliberately not captured, with the reason.
	notCaptured := map[string]string{
		"NewAppleMDMMultiPayloadGuardScreen":     "needs a decoded multi-payload policy; reached only from the Apple policy edit path",
		"NewAppleMDMPayloadsFormScreenForEdit":   "edit rehydration needs a decoded policy",
		"NewWindowsMDMOMAURIFormScreenForEdit":   "edit rehydration needs a decoded policy and catalog",
		"NewWindowsMDMRegistryFormScreenForEdit": "edit rehydration needs a decoded policy",
		"NewWorkflowAuthoringScreen":             "template-seeded authoring; the blank variant is captured",
	}
	files, _ := filepath.Glob("*.go")
	var missing []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, line := range strings.Split(string(src), "\n") {
			if !strings.HasPrefix(line, "func New") || !strings.Contains(line, "Screen(") {
				continue
			}
			name := strings.TrimPrefix(line, "func ")
			name = name[:strings.Index(name, "(")]
			if !covered[name] && notCaptured[name] == "" {
				missing = append(missing, name)
			}
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Logf("constructor %s has no baseline state (add one or list it with a reason)", m)
	}
}
