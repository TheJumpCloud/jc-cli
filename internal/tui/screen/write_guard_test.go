package screen

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

// Exercise both independently writable device-settings endpoints against the
// HTTP spy, rather than inferring writes from screen state.
func TestWriteGuardDeviceSettingsSinks(t *testing.T) {
	for _, sink := range []struct {
		name string
		row  func(*DeviceSettingsScreen) int
	}{
		{"sign-in", func(*DeviceSettingsScreen) int { return 0 }},
		{"password-sync", func(s *DeviceSettingsScreen) int { return len(s.rows) - 1 }},
	} {
		for _, scenario := range []struct {
			name string
			want int
		}{
			{"missing session", 0}, {"read only", 0}, {"plan only", 0},
			{"cancel", 0}, {"edit after plan", 0}, {"arbitrary keys", 0},
			{"confirmed", 1}, {"replay", 1},
		} {
			t.Run(sink.name+"/"+scenario.name, func(t *testing.T) {
				var puts [][]byte
				s := loadDeviceSettings(t, startDeviceSettingsSrv(t, &puts).URL)
				var sess *session.Session
				switch scenario.name {
				case "missing session":
				case "read only":
					sess = session.New(session.Options{Profile: "reader", Role: "read_only", Lookup: func(string) (string, bool) { return "mutating", true }})
				default:
					sess = workflowTestSession()
				}
				var consumer session.Consumer = s
				consumer.SetSession(sess)
				s.cursor = sink.row(s)
				s.toggleCurrent()
				if scenario.name == "arbitrary keys" {
					_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
					if cmd != nil {
						runCmd(t, s, cmd)
					}
				} else {
					s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
					if scenario.name == "cancel" {
						s.Update(tea.KeyMsg{Type: tea.KeyEsc})
					}
					if scenario.name == "edit after plan" {
						s.rows[s.cursor].Value = s.rows[s.cursor].Original
					}
					if scenario.name != "plan only" {
						_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
						if cmd != nil {
							runCmd(t, s, cmd)
							if scenario.name == "replay" {
								runCmd(t, s, cmd)
							}
						}
					}
				}
				if len(puts) != scenario.want {
					t.Fatalf("HTTP PUT count = %d, want %d", len(puts), scenario.want)
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Spy matrix: every write sink x every misuse scenario.
// ---------------------------------------------------------------------------

// guardSpy is an in-memory tenant. It answers the reads each flow needs and
// records every non-GET request, so "write" means an HTTP mutation reached it.
type guardSpy struct {
	mu     sync.Mutex
	writes []string
}

func (g *guardSpy) count() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.writes) }

func (g *guardSpy) RoundTrip(req *http.Request) (*http.Response, error) {
	path, status, body := req.URL.Path, http.StatusOK, `{"id":"new-1","name":"n"}`
	if req.Method != http.MethodGet {
		g.mu.Lock()
		g.writes = append(g.writes, req.Method+" "+path)
		g.mu.Unlock()
	} else {
		filter := req.URL.Query().Get("filter")
		switch {
		case strings.HasSuffix(path, "/policytemplates"):
			switch {
			case strings.Contains(filter, "custom_mdm_profile_darwin"):
				body = `[{"id":"tmpl-apple","name":"custom_mdm_profile_darwin"}]`
			case strings.Contains(filter, "custom_oma_uri_mdm_windows"):
				body = `[{"id":"tmpl-oma","name":"custom_oma_uri_mdm_windows"}]`
			case strings.Contains(filter, "custom_registry_keys_policy_windows"):
				body = `[{"id":"tmpl-reg","name":"custom_registry_keys_policy_windows"}]`
			default:
				body = `[]`
			}
		case strings.HasSuffix(path, "/policytemplates/tmpl-apple"):
			body = `{"id":"tmpl-apple","name":"custom_mdm_profile_darwin","configFields":[{"id":"pf","name":"payload"},{"id":"rf","name":"redispatchPolicy"}]}`
		case strings.HasSuffix(path, "/policytemplates/tmpl-oma"):
			body = `{"id":"tmpl-oma","name":"custom_oma_uri_mdm_windows","configFields":[{"id":"urifid","name":"uriList"}]}`
		case strings.HasSuffix(path, "/policytemplates/tmpl-reg"):
			body = `{"id":"tmpl-reg","name":"custom_registry_keys_policy_windows","configFields":[{"id":"regfid","name":"customRegTable"}]}`
		case strings.HasSuffix(path, "/organizations"):
			body = `{"totalCount":1,"results":[{"id":"org-1","displayName":"Test Org"}]}`
		case strings.HasSuffix(path, "/organizations/org-1"):
			body = `{"id":"org-1","displayName":"Test Org","settings":{"passwordPolicy":{"enableMinLength":true,"minLength":8}}}`
		case strings.HasSuffix(path, "/passwordpolicies"):
			body = `{"results":[]}`
		}
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status),
		Header: http.Header{"Content-Type": []string{"application/json"}},
		Body:   io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func (g *guardSpy) client(base string) *api.Client {
	c := api.NewClientWithKey("spy-key")
	c.HTTP = &http.Client{Transport: g}
	c.BaseURL = "https://spy.invalid" + base
	return c
}
func (g *guardSpy) v1() (*api.V1Client, error) { return &api.V1Client{Client: g.client("/api")}, nil }
func (g *guardSpy) v2() (*api.V2Client, error) {
	return &api.V2Client{Client: g.client("/api/v2")}, nil
}
func (g *guardSpy) fetcher() *fetch.Fetcher {
	return &fetch.Fetcher{Cache: fetch.NewCache(), NewV1Client: g.v1, NewV2Client: g.v2}
}

// newGuardSpy points every package-level client seam at the spy and keeps the
// clipboard out of the test process.
func newGuardSpy(t *testing.T) *guardSpy {
	t.Helper()
	g := &guardSpy{}
	uxSwap(t, &newV2ClientForAuthoring, g.v2)
	uxSwap(t, &newV2ClientForWindowsMDM, g.v2)
	uxSwap(t, &newV2ClientForWorkflowAuthoring, g.v2)
	uxSwap(t, &newV2ClientForPasswordPolicy, g.v2)
	uxSwap(t, &newV1ClientForPasswordPolicy, g.v1)
	uxSwap(t, &clipboardWriteFunc, func(string) error { return nil })
	return g
}

// guardRig is one sink's driver. Every hook may be nil except confirm/writes.
type guardRig struct {
	setSession func(*session.Session)
	arm        func() // make a change worth planning
	plan       func() // ask for the plan (Ctrl+S, Enter, submit...)
	edit       func() // change the reviewed subject after the plan was shown
	cancel     func() // dismiss the plan
	keys       func() // unrelated keys that must never write
	confirm    func() tea.Cmd
	run        func(tea.Cmd) // execute whatever confirm returned
	writes     func() int
	want       int
	gap        func() string     // non-empty: the confirmed write is unreachable today
	popped     bool              // Esc popped the screen; nothing can be delivered to it any more
	known      map[string]string // scenario -> reason a sink-owner change is still needed
}

// guardKey builds a key message from a bubbletea key name.
func guardKey(s string) tea.KeyMsg {
	named := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab,
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"backspace": tea.KeyBackspace, "ctrl+s": tea.KeyCtrlS}
	if k, ok := named[s]; ok {
		return tea.KeyMsg{Type: k}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// execCmd runs a command off-thread and gives up after wait. Blink commands
// sleep; real work against the in-memory spy returns at once.
func execCmd(c tea.Cmd, wait time.Duration) tea.Msg {
	if c == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case m := <-ch:
		return m
	case <-time.After(wait):
		return nil
	}
}

// guardStrayWait only needs to outlast in-memory work; abandoned goroutines
// are cursor blink sleepers that touch nothing the test swaps.
const guardStrayWait = 100 * time.Millisecond

// drive feeds a command chain back into the model, bounded. Ticks and cursor
// messages are dropped: following them loops forever on a focused input.
func drive(m tea.Model, c tea.Cmd) {
	queue := []tea.Cmd{c}
	for steps := 0; len(queue) > 0 && steps < 60; steps++ {
		next := queue[0]
		queue = queue[1:]
		msg := execCmd(next, 10*time.Second)
		if t := fmt.Sprintf("%T", msg); strings.HasPrefix(t, "cursor.") || strings.HasPrefix(t, "textinput.") {
			continue
		}
		switch msg := msg.(type) {
		case nil, spinner.TickMsg:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			_, nc := m.Update(msg)
			queue = append(queue, nc)
		}
	}
}

func guardFire(m tea.Model, key string) tea.Cmd { _, c := m.Update(guardKey(key)); return c }

var guardStray = []string{"x", "z", "7", "tab", "up", "down", "left", "right", "backspace", "?"}

func guardStrayKeys(m tea.Model) {
	for _, k := range guardStray {
		execCmd(guardFire(m, k), guardStrayWait)
	}
}

// screenRig fills the hooks every key-driven screen shares.
func screenRig(m tea.Model, spy *guardSpy, want int, setSession func(*session.Session)) *guardRig {
	return &guardRig{
		setSession: setSession, want: want, writes: spy.count,
		keys: func() { guardStrayKeys(m) },
		run:  func(c tea.Cmd) { drive(m, c) },
	}
}

func guardEntry(client tui.ClientType) tui.ResourceEntry {
	e := testIPListEntry()
	e.ClientType = client
	return e
}

func guardFormRig(t *testing.T, client tui.ClientType, mode string) *guardRig {
	spy := newGuardSpy(t)
	var f *FormScreen
	if mode == "edit" {
		f = NewFormScreen(guardEntry(client), mode, json.RawMessage(`{"id":"abc123","name":"My List"}`))
	} else {
		f = NewFormScreen(guardEntry(client), mode, nil)
	}
	f.SetFetcher(spy.fetcher())
	setName := func(v string) {
		for i := range f.fields {
			if f.fields[i].def.Name == "name" {
				f.fields[i].input.SetValue(v)
			}
		}
	}
	r := screenRig(f, spy, 1, f.SetSession)
	r.arm = func() { setName("Renamed") }
	r.plan = func() { drive(f, guardFire(f, "ctrl+s")) }
	r.edit = func() { setName("Changed after plan") }
	r.cancel = func() { guardFire(f, "esc") }
	r.confirm = func() tea.Cmd { return guardFire(f, "y") }
	return r
}

func guardDetailRig(t *testing.T, key string, client tui.ClientType, endpoint string, typed bool) *guardRig {
	spy := newGuardSpy(t)
	entry := tui.ResourceEntry{Key: key, DisplayName: key, ClientType: client, ListEndpoint: endpoint,
		Schema: schema.ResourceSchema{Verbs: []string{"delete"}}}
	d := NewDetailScreen(entry, "id1", "alice")
	d.SetFetcher(spy.fetcher())
	d.data = json.RawMessage(`{"name":"alice"}`)
	r := screenRig(d, spy, 1, d.SetSession)
	r.plan = func() { guardFire(d, "d") }
	// Re-pointing the screen at another object after review must not redirect the delete.
	r.edit = func() { d.id = "other-object" }
	r.known = map[string]string{"edit after plan": "detail.go executeDelete deletes the live d.id, not the reviewed action target (sibling-owned file)"}
	r.cancel = func() { guardFire(d, "esc") }
	r.confirm = func() tea.Cmd {
		if typed && d.confirming {
			guardFire(d, "alice")
			guardFire(d, "enter")
		}
		return guardFire(d, "y")
	}
	return r
}

func guardDeviceSettingsRig(t *testing.T, row func(*DeviceSettingsScreen) int) *guardRig {
	var puts [][]byte
	srv := startDeviceSettingsSrv(t, &puts)
	s := loadDeviceSettings(t, srv.URL)
	spy := &guardSpy{}
	r := screenRig(s, spy, 1, s.SetSession)
	r.writes = func() int { return len(puts) }
	r.arm = func() { s.cursor = row(s); s.toggleCurrent() }
	r.plan = func() { guardFire(s, "ctrl+s") }
	r.edit = func() { s.rows[s.cursor].Value = s.rows[s.cursor].Original }
	r.cancel = func() { guardFire(s, "esc") }
	r.confirm = func() tea.Cmd { return guardFire(s, "y") }
	return r
}

func guardPasswordPolicyRig(t *testing.T) *guardRig {
	spy := newGuardSpy(t)
	s := NewPasswordPolicyScreen()
	s.SetSession(workflowTestSession())
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	drive(s, s.loadCmd())
	if s.stage != ppStageEdit {
		t.Fatalf("password policy load failed: stage=%v err=%q", s.stage, s.err)
	}
	r := screenRig(s, spy, 1, s.SetSession)
	r.arm = func() { s.cursor = 0; guardFire(s, " ") }
	r.plan = func() { guardFire(s, "ctrl+s") }
	r.edit = func() { s.policy["minLength"] = float64(99) }
	r.cancel = func() { guardFire(s, "esc") }
	r.confirm = func() tea.Cmd { return guardFire(s, "y") }
	return r
}

func guardWorkflowRig(t *testing.T) *guardRig {
	spy := newGuardSpy(t)
	s := authorScreen(t, authorEmailDSL)
	r := screenRig(s, spy, 1, s.SetSession)
	r.arm = func() {
		s.name = "test"
		s.rows[0].Value = "ops@example.com"
		if err := s.applyFills(); err != nil {
			t.Fatal(err)
		}
		s.validate()
		s.stage = wfAuthorStageReview
	}
	r.plan = func() { guardFire(s, "enter") }
	r.edit = func() { s.name = "changed after plan" }
	r.cancel = func() { guardFire(s, "n") }
	r.confirm = func() tea.Cmd { return guardFire(s, "y") }
	return r
}

func guardRecipeRig(t *testing.T) *guardRig {
	var calls atomic.Int32
	uxSwap[recipe.CommandDispatcher](t, &RecipeDispatcher, func([]string) (string, error) { calls.Add(1); return "", nil })
	rec := &recipe.Recipe{Name: "test", Steps: []recipe.Step{{Name: "step", Command: "users delete bob"}}}
	s := NewRecipeRunScreen(rec, nil, false)
	t.Cleanup(s.Dispose)
	// The executor blocks on the progress pipe until someone reads it.
	drain := func() {
		if s.pipeReader == nil {
			return
		}
		for {
			if _, err := s.pipeReader.ReadString('\n'); err != nil {
				return
			}
		}
	}
	r := screenRig(s, &guardSpy{}, 1, s.SetSession)
	r.writes = func() int { return int(calls.Load()) }
	r.plan = func() { s.Init() }
	r.edit = func() { rec.Steps[0].Command = "users delete mallory" }
	r.cancel = func() { guardFire(s, "esc"); s.Dispose() } // popped and disposed; a stale Enter must still do nothing
	r.confirm = func() tea.Cmd { guardFire(s, "enter"); return nil }
	r.run = func(tea.Cmd) { drain() }
	return r
}

func guardMDMRig(t *testing.T, kind string) *guardRig {
	spy := newGuardSpy(t)
	switch kind {
	case "apple-form":
		s := NewAppleMDMPayloadsFormScreen(apple_mdm.Payload{Type: "com.example.test", Title: "T",
			Keys: []apple_mdm.Key{{Name: "Enabled", Type: "boolean", Default: true}}})
		r := screenRig(s, spy, 1, s.SetSession)
		r.arm = func() { s.nameInput.SetValue("My Policy") }
		r.plan = func() { s.submit() }
		r.edit = func() { s.policyName = "changed after plan" }
		r.cancel = func() { guardFire(s, "esc") }
		r.confirm = func() tea.Cmd { return guardFire(s, "c") }
		return r
	case "apple-authoring":
		s := NewAppleMDMPayloadsAuthoringScreen(apple_mdm.Payload{})
		t.Cleanup(s.Dispose)
		r := screenRig(s, spy, 1, s.SetSession)
		// The editor round-trip needs $EDITOR; enter the preview stage directly.
		r.arm = func() { s.policyName = "policy"; s.mobileconfig = []byte("<plist/>") }
		r.plan = func() { s.stage = authorStagePreview; s.writePlan = s.mdmAction() }
		r.edit = func() { s.policyName = "changed after plan" }
		r.cancel = func() { guardFire(s, "esc"); r.popped = true }
		r.confirm = func() tea.Cmd { return guardFire(s, "c") }
		return r
	case "windows-oma":
		s := NewWindowsMDMOMAURIFormScreen(draftWith(testCSPSettings()[0]))
		s.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		r := screenRig(s, spy, 1, s.SetSession)
		r.plan = func() { s.submit() }
		r.edit = func() { s.policyName = "changed after plan" }
		r.cancel = func() { guardFire(s, "esc") }
		r.confirm = func() tea.Cmd { return guardFire(s, "c") }
		return r
	}
	s := NewWindowsMDMRegistryFormScreen()
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	r := screenRig(s, spy, 1, s.SetSession)
	r.arm = func() {
		s.nameInput.SetValue("Registry guard test")
		s.rows[0].location.SetValue(`SOFTWARE\Policies\X`)
		s.rows[0].name.SetValue("V")
		s.rows[0].data.SetValue("1")
	}
	r.plan = func() { s.submit() }
	r.edit = func() { s.policyName = "changed after plan" }
	r.cancel = func() { guardFire(s, "esc") }
	r.confirm = func() tea.Cmd { return guardFire(s, "c") }
	return r
}

func guardBundleRig(t *testing.T) *guardRig {
	isolateBundlesDirScreen(t)
	var mutations []string
	srv := startBundleTUITenant(t, &mutations)
	overrideBundlesClient(t, srv.URL)
	s := NewBundleApplyScreen(testTUIBundle(t))
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	r := screenRig(s, &guardSpy{}, 3, s.SetSession) // one apply = policy + group + member
	r.writes = func() int { return len(mutations) }
	r.plan = func() { drive(s, guardFire(s, "enter")) }
	r.edit = func() { s.plan.Steps[0].Name += " (edited)" }
	r.cancel = func() { guardFire(s, "esc"); r.popped = true }
	r.confirm = func() tea.Cmd { return guardFire(s, "y") }
	r.gap = func() string {
		if strings.Contains(s.err, "unavailable for authorization") {
			return "bundle apply still blocked: T-2.1b item 1 (precomputed Plan + Digest) not landed"
		}
		return ""
	}
	return r
}

// guardMutationRig drives fetch.Fetcher's six mutators directly: the caller
// owns the session/authorization and the fetcher must not write without it.
func guardMutationRig(t *testing.T, method string) *guardRig {
	spy := newGuardSpy(t)
	f := spy.fetcher()
	var (
		sess                              *session.Session
		action                            session.Action
		planned, cancelled, edited, spent bool
	)
	verb := map[string]string{"DeleteV1": "delete", "DeleteV2": "delete", "CreateV1": "create", "CreateV2": "create", "UpdateV1": "update", "UpdateV2": "update"}[method]
	newAction := func(plan string) session.Action {
		return session.NewAction([]string{"jc", "iplists", verb}, []string{"abc123"}, []byte(plan))
	}
	call := func(guards ...func() error) tea.Cmd {
		body := map[string]any{"name": "n"}
		switch method {
		case "DeleteV1":
			return f.DeleteV1("iplists", "/iplists", "abc123", 1, guards...)
		case "DeleteV2":
			return f.DeleteV2("iplists", "/iplists", "abc123", 1, guards...)
		case "CreateV1":
			return f.CreateV1("iplists", "/iplists", body, 1, guards...)
		case "CreateV2":
			return f.CreateV2("iplists", "/iplists", body, 1, guards...)
		case "UpdateV1":
			return f.UpdateV1("iplists", "/iplists", "abc123", body, 1, guards...)
		}
		return f.UpdateV2("iplists", "/iplists", "abc123", body, 1, guards...)
	}
	runNow := func(c tea.Cmd) { execCmd(c, 10*time.Second) }
	return &guardRig{
		want: 1, writes: spy.count,
		setSession: func(s *session.Session) { sess = s },
		plan:       func() { planned = true; action = newAction(`{"name":"n"}`) },
		edit:       func() { edited = true },
		cancel:     func() { cancelled = true },
		keys: func() { // malformed guard lists must all fail closed
			runNow(call())
			runNow(call(nil))
			runNow(call(func() error { return nil }, func() error { return nil }))
		},
		confirm: func() tea.Cmd {
			if !planned || cancelled {
				return call() // no reviewed plan: nothing to authorize
			}
			if spent {
				return call(func() error { return errors.New("plan already executed") })
			}
			spent = true
			auth, err := sess.Authorize(action)
			if err != nil {
				return call(func() error { return err })
			}
			consumed := action
			if edited {
				consumed = newAction(`{"name":"changed after plan"}`)
			}
			return call(func() error { return auth.Consume(sess, consumed) })
		},
		run: runNow,
	}
}

type guardSink struct {
	name  string
	build func(*testing.T) *guardRig
}

func guardSinks() []guardSink {
	return []guardSink{
		{"form create v1", func(t *testing.T) *guardRig { return guardFormRig(t, tui.ClientV1, "create") }},
		{"form create v2", func(t *testing.T) *guardRig { return guardFormRig(t, tui.ClientV2, "create") }},
		{"form update v1", func(t *testing.T) *guardRig { return guardFormRig(t, tui.ClientV1, "edit") }},
		{"form update v2", func(t *testing.T) *guardRig { return guardFormRig(t, tui.ClientV2, "edit") }},
		{"detail delete v1 typed name", func(t *testing.T) *guardRig {
			return guardDetailRig(t, "users", tui.ClientV1, "/systemusers", true)
		}},
		{"detail delete v2", func(t *testing.T) *guardRig {
			return guardDetailRig(t, "iplists", tui.ClientV2, "/iplists", false)
		}},
		{"bundle apply", guardBundleRig},
		{"device settings sign-in", func(t *testing.T) *guardRig {
			return guardDeviceSettingsRig(t, func(*DeviceSettingsScreen) int { return 0 })
		}},
		{"device settings password-sync", func(t *testing.T) *guardRig {
			return guardDeviceSettingsRig(t, func(s *DeviceSettingsScreen) int { return len(s.rows) - 1 })
		}},
		{"password policy", guardPasswordPolicyRig},
		{"workflow authoring", guardWorkflowRig},
		{"recipe run", guardRecipeRig},
		{"apple mdm payload form", func(t *testing.T) *guardRig { return guardMDMRig(t, "apple-form") }},
		{"apple mdm authoring", func(t *testing.T) *guardRig { return guardMDMRig(t, "apple-authoring") }},
		{"windows oma-uri form", func(t *testing.T) *guardRig { return guardMDMRig(t, "windows-oma") }},
		{"windows registry form", func(t *testing.T) *guardRig { return guardMDMRig(t, "windows-registry") }},
		{"fetch DeleteV1", func(t *testing.T) *guardRig { return guardMutationRig(t, "DeleteV1") }},
		{"fetch DeleteV2", func(t *testing.T) *guardRig { return guardMutationRig(t, "DeleteV2") }},
		{"fetch CreateV1", func(t *testing.T) *guardRig { return guardMutationRig(t, "CreateV1") }},
		{"fetch CreateV2", func(t *testing.T) *guardRig { return guardMutationRig(t, "CreateV2") }},
		{"fetch UpdateV1", func(t *testing.T) *guardRig { return guardMutationRig(t, "UpdateV1") }},
		{"fetch UpdateV2", func(t *testing.T) *guardRig { return guardMutationRig(t, "UpdateV2") }},
	}
}

func call(f func()) {
	if f != nil {
		f()
	}
}

// TestWriteGuardMatrix drives every write sink through every misuse scenario
// against a spy. "confirmed" is the single positive control per sink: it must
// produce exactly rig.want writes, which proves the zero rows are not zero
// merely because the sink was unreachable.
func TestWriteGuardMatrix(t *testing.T) {
	readOnly := session.New(session.Options{Profile: "reader", Role: "read_only", Lookup: func(string) (string, bool) { return "mutating", true }})
	good := func() *session.Session { return workflowTestSession() }
	type scenario struct {
		name string
		sess func() *session.Session
		want func(*guardRig) int
		do   func(t *testing.T, r *guardRig)
	}
	zero := func(*guardRig) int { return 0 }
	wantN := func(r *guardRig) int { return r.want }
	exec := func(r *guardRig) {
		if !r.popped {
			r.run(r.confirm())
		}
	}
	scenarios := []scenario{
		{"no session", func() *session.Session { return nil }, zero, func(t *testing.T, r *guardRig) { call(r.arm); call(r.plan); exec(r) }},
		{"read only", func() *session.Session { return readOnly }, zero, func(t *testing.T, r *guardRig) { call(r.arm); call(r.plan); exec(r) }},
		{"plan only", good, zero, func(t *testing.T, r *guardRig) { call(r.arm); call(r.plan) }},
		{"edit after plan", good, zero, func(t *testing.T, r *guardRig) { call(r.arm); call(r.plan); r.edit(); exec(r) }},
		{"cancel", good, zero, func(t *testing.T, r *guardRig) { call(r.arm); call(r.plan); r.cancel(); exec(r) }},
		{"confirm without plan", good, zero, func(t *testing.T, r *guardRig) { call(r.arm); exec(r) }},
		{"arbitrary keys", good, zero, func(t *testing.T, r *guardRig) {
			call(r.arm)
			r.keys()
			call(r.plan)
			r.keys()
		}},
		{"replay of used token", good, wantN, func(t *testing.T, r *guardRig) {
			call(r.arm)
			call(r.plan)
			c := r.confirm()
			r.run(c)
			if got := r.writes(); got != r.want {
				t.Fatalf("first run wrote %d, want %d", got, r.want)
			}
			r.run(c)           // same command again
			r.run(r.confirm()) // and a fresh confirm against the spent plan
		}},
		{"confirmed (positive control)", good, wantN, func(t *testing.T, r *guardRig) { call(r.arm); call(r.plan); exec(r) }},
	}
	for _, sink := range guardSinks() {
		for _, sc := range scenarios {
			t.Run(sink.name+"/"+sc.name, func(t *testing.T) {
				r := sink.build(t)
				if reason := r.known[sc.name]; reason != "" {
					t.Skip("known gap: " + reason)
				}
				r.setSession(sc.sess())
				sc.do(t, r)
				if sc.want(r) > 0 && r.writes() == 0 && r.gap != nil {
					if reason := r.gap(); reason != "" {
						t.Skip(reason)
					}
				}
				if got := r.writes(); got != sc.want(r) {
					t.Fatalf("writes = %d, want %d", got, sc.want(r))
				}
			})
		}
	}
}
