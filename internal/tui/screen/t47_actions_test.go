package screen

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
)

// These tests drive the detail action flow through the real App and a real
// actions.Registry over the fake transport. The operations are stand-ins with
// the real registry's contract (plan, token, class from the session); the wire
// shapes of the production operations are pinned by internal/cmd's tests.

type t47Wire struct {
	mu   sync.Mutex
	reqs []string // "METHOD path body"
}

func (w *t47Wire) handler(status int, body string) uxHandler {
	return func(r *http.Request, b []byte) (int, string) {
		w.mu.Lock()
		w.reqs = append(w.reqs, r.Method+" "+r.URL.Path+" "+string(b))
		w.mu.Unlock()
		return status, body
	}
}

func (w *t47Wire) count(prefix string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, r := range w.reqs {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func (w *t47Wire) writes() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, r := range w.reqs {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}

func t47Class(path string) (string, bool) {
	switch path {
	case "jc users lock", "jc graph unbind", "jc devices erase":
		return "destructive", true
	}
	return "mutating", true
}

// t47Ops are users operations whose requests are the ones the real adapters send.
func t47Ops() []actions.Op {
	name := func(ctx context.Context, rd actions.Reader, id string) string {
		raw, err := rd.Read(ctx, actions.V1, "/systemusers/"+id)
		if err != nil {
			return ""
		}
		var o struct {
			Username string `json:"username"`
		}
		_ = json.Unmarshal(raw, &o)
		return o.Username
	}
	one := func(n, label, verb, done string, req func(id string) actions.Request) actions.Op {
		return actions.Op{Name: n, Label: label, Path: []string{"jc", "users", verb}, Resources: []string{"users"}, Done: done,
			Build: func(ctx context.Context, rd actions.Reader, p actions.Params) (actions.Built, error) {
				id := p.IDs[0]
				return actions.Built{Name: name(ctx, rd, id), After: map[string]any{"action": n}, Steps: []actions.Step{{ID: id, Req: req(id)}}}, nil
			}}
	}
	graphOp := func(n, label, op string) actions.Op {
		return actions.Op{Name: n, Label: label, Path: []string{"jc", "graph", n}, Resources: []string{"users"}, Done: actions.StatusApplied,
			TargetKinds: []string{"user_group", "application"},
			Build: func(ctx context.Context, rd actions.Reader, p actions.Params) (actions.Built, error) {
				id := p.IDs[0]
				b := actions.Built{Name: n + " " + name(ctx, rd, id), After: map[string]any{"op": op, "type": p.Target.Kind, "id": p.Target.ID}}
				b.Steps = []actions.Step{{ID: id, Req: actions.Request{API: actions.V2, Call: actions.Create, Path: "/users/" + id + "/associations",
					Body: map[string]any{"op": op, "type": p.Target.Kind, "id": p.Target.ID}}}}
				return b, nil
			}}
	}
	return []actions.Op{
		one("lock", "Lock account", "lock", actions.StatusApplied, func(id string) actions.Request {
			return actions.Request{API: actions.V1, Call: actions.Update, Path: "/systemusers/" + id, Body: map[string]any{"account_locked": true}}
		}),
		one("reset-mfa", "Reset MFA", "reset-mfa", actions.StatusAccepted, func(id string) actions.Request {
			return actions.Request{API: actions.V1, Call: actions.Post, Path: "/systemusers/" + id + "/resetmfa"}
		}),
		one("reset-password", "Reset password", "reset-password", actions.StatusQueued, func(id string) actions.Request {
			return actions.Request{API: actions.V1, Call: actions.Post, Path: "/systemusers/" + id + "/expire"}
		}),
		{Name: "delete", Label: "Delete user", Path: []string{"jc", "users", "delete"}, Resources: []string{"users"}, Done: actions.StatusAccepted,
			Build: func(context.Context, actions.Reader, actions.Params) (actions.Built, error) {
				return actions.Built{}, nil
			}},
		graphOp("bind", "Add association", "add"),
		graphOp("unbind", "Remove association", "remove"),
	}
}

type t47Env struct {
	*uxEnv
	wire *t47Wire
	sess *session.Session
	det  *DetailScreen
	d    *uxDriver
}

// t47Mount mounts the user detail under the App with a registry installed.
// setup registers overrides before the shared routes (first registration wins).
func t47Mount(t *testing.T, role string, provider bool, setup func(*t47Env)) *t47Env {
	t.Helper()
	e := newUXEnv(t)
	te := &t47Env{uxEnv: e, wire: &t47Wire{}}
	if provider {
		uxSwap(t, &DetailActions, ActionsProvider)
	} else {
		uxSwap(t, &DetailActions, nil)
	}
	te.sess = session.New(session.Options{Profile: "ops", Role: role, Lookup: t47Class})
	if provider {
		te.sess.WithActions(actions.New(te.sess, actions.Clients{V1: e.Net.V1, V2: e.Net.V2}, t47Ops()))
	}
	id := t36UserID
	if setup != nil {
		setup(te) // before the defaults: the first registration wins
	}
	e.Net.On("PUT", "/api/systemusers/"+id, te.wire.handler(200, `{}`))
	e.Net.On("POST", "/api/systemusers/"+id+"/resetmfa", te.wire.handler(200, `{}`))
	e.Net.On("POST", "/api/systemusers/"+id+"/expire", te.wire.handler(200, `{}`))
	e.Net.On("POST", "/api/v2/users/"+id+"/associations", te.wire.handler(204, ``))
	e.Net.On("DELETE", "/api/systemusers/"+id, te.wire.handler(200, `{}`))
	t36Routes(e)
	e.Net.On("GET", "/api/systemusers/"+id, func(r *http.Request, b []byte) (int, string) {
		te.wire.handler(200, "")(r, b)
		return 200, string(uxUsers(3)[0])
	})
	entry := t26Users(e)
	te.det = NewDetailScreen(entry, id, "user01")
	te.d = t26Mount(e, NewListScreen(entry), 100, 30, te.sess)
	te.d.Send(tui.PushScreenMsg{Screen: te.det})
	te.d.Settle()
	if te.det.data == nil {
		t.Fatal("detail did not load")
	}
	return te
}

func t47Foot(d *uxDriver) string { return uxFooter(d.View()) }

// pick moves the chooser to the row containing label and chooses it.
func (te *t47Env) choose(label string) {
	te.t.Helper()
	te.d.Key("A")
	te.d.Settle()
	for i := 0; i < 12 && !strings.Contains(t47Focus(te.d.View()), label); i++ {
		te.d.Key("j")
	}
	if !strings.Contains(t47Focus(te.d.View()), label) {
		te.t.Fatalf("chooser has no row %q:\n%s", label, te.d.View())
	}
	te.d.Key("enter")
	te.d.Settle()
}

// t47Focus is the chooser or list line carrying the focus marker (any glyph set).
func t47Focus(view string) string {
	g := style.Glyphs().Selected
	for _, l := range strings.Split(view, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), g) {
			return l
		}
	}
	return ""
}

func (te *t47Env) typeAndConfirm(phrase string) {
	te.d.Type(phrase)
	te.d.Key("enter", "y")
	te.d.Settle()
}

// A advertises the chooser; it lists the actions with a text marker on
// destructive ones and never lists delete or unbind.
func TestT47ChooserListsAvailableActions(t *testing.T) {
	te := t47Mount(t, "", true, nil)
	if f := t47Foot(te.d); !strings.Contains(f, "A:actions") {
		t.Fatalf("footer does not advertise A: %q", f)
	}
	te.d.Key("A")
	te.d.Settle()
	v := te.d.View()
	for _, want := range []string{"Actions for user user01", "Lock account [destructive]", "Reset MFA", "Reset password", "Add association: User Groups", "Add association: Applications"} {
		if !strings.Contains(v, want) {
			t.Errorf("chooser lacks %q:\n%s", want, v)
		}
	}
	for _, bad := range []string{"Delete user", "Remove association"} {
		if strings.Contains(v, bad) {
			t.Errorf("chooser offers %q", bad)
		}
	}
	if f := t47Foot(te.d); !strings.Contains(f, "enter:choose") || !strings.Contains(f, "esc:cancel") {
		t.Errorf("chooser footer %q", f)
	}
	// esc closes it with no request beyond the load.
	te.d.Key("esc")
	te.d.Settle()
	if strings.Contains(te.d.View(), "Actions for user") || len(te.wire.writes()) != 0 {
		t.Fatalf("esc did not close the chooser cleanly:\n%s", te.d.View())
	}
	// "." is the hidden alias.
	te.d.Key(".")
	te.d.Settle()
	if !strings.Contains(te.d.View(), "Actions for user user01") {
		t.Fatalf(". did not open the chooser:\n%s", te.d.View())
	}
}

// Destructive: the review requires the typed name. A plain y writes nothing; the
// name then y writes exactly once, and the result names what happened.
func TestT47DestructiveActionNeedsTypedPhrase(t *testing.T) {
	te := t47Mount(t, "", true, nil)
	te.choose("Lock account")
	if v := te.d.View(); !strings.Contains(v, "Type user01 then enter") || !strings.Contains(v, "WARNING: Destructive action") {
		t.Fatalf("no typed review:\n%s", v)
	}
	if te.det.confirm.Phase() != component.PhaseTyping {
		t.Fatal("not typing")
	}
	te.d.Key("Y") // capital Y is text while typing, never a confirmation
	te.d.Settle()
	if n := len(te.wire.writes()); n != 0 {
		t.Fatalf("typing %d writes", n)
	}
	te.d.Key("backspace")
	te.typeAndConfirm("user01")
	w := te.wire.writes()
	if len(w) != 1 || !strings.HasPrefix(w[0], "PUT /api/systemusers/"+t36UserID+" ") || !strings.Contains(w[0], `"account_locked":true`) {
		t.Fatalf("writes = %v", w)
	}
	if v := te.d.View(); !strings.Contains(v, "Lock account user01: applied") {
		t.Fatalf("result not shown:\n%s", v)
	}
}

// Without the typed phrase nothing is written, whatever else is pressed.
func TestT47PlainYWritesNothingForDestructive(t *testing.T) {
	te := t47Mount(t, "", true, nil)
	te.choose("Lock account")
	te.d.Key("y", "y", "enter", "y")
	te.d.Settle()
	if n := len(te.wire.writes()); n != 0 {
		t.Fatalf("a destructive action wrote %d times without the typed phrase", n)
	}
	te.d.Key("esc")
	te.d.Settle()
	if te.det.Confirming() || len(te.wire.writes()) != 0 {
		t.Fatal("esc did not cancel the plan")
	}
}

// Mutating actions confirm with y. accepted and queued never read as applied.
func TestT47ResultWordingNeverOverstates(t *testing.T) {
	cases := []struct{ action, want, bad string }{
		{"Reset MFA", "accepted, not verified", "applied"},
		{"Reset password", "queued, not yet run", "applied"},
	}
	for _, c := range cases {
		t.Run(c.action, func(t *testing.T) {
			te := t47Mount(t, "", true, nil)
			te.choose(c.action)
			if te.det.confirm.Phase() != component.PhaseArmed {
				t.Fatalf("mutating action needs no phrase:\n%s", te.d.View())
			}
			te.d.Key("y")
			te.d.Settle()
			if n := len(te.wire.writes()); n != 1 {
				t.Fatalf("writes = %v", te.wire.writes())
			}
			v := te.d.View()
			if !strings.Contains(v, c.action+" user01: "+c.want) || strings.Contains(v, ": "+c.bad) {
				t.Fatalf("wording:\n%s", v)
			}
		})
	}
}

// The flash severity per status: only applied is Success.
func TestT47ActionDoneSeverity(t *testing.T) {
	for status, want := range map[string]component.Severity{
		actions.StatusApplied: component.Success, actions.StatusAccepted: component.Info, actions.StatusQueued: component.Info,
		actions.StatusPartial: component.Warn, actions.StatusUnverified: component.Warn, actions.StatusFailed: component.Error, "": component.Error,
	} {
		d := t43Detail(t, "users", "u1", "alice", `{"username":"alice"}`, 80, 24)
		d.actRunning = true
		cmd := d.actionDone(detailActionResultMsg{what: "Lock account", res: actions.Result{Status: status, Message: "m"}})
		var flash tui.FlashMsg
		found := false
		for _, c := range t47Flatten(cmd) {
			if f, ok := c().(tui.FlashMsg); ok {
				flash, found = f, true
			}
		}
		if !found || flash.Severity != want {
			t.Errorf("status %q: flash %+v (found %v), want severity %v", status, flash, found, want)
		}
		if d.actRunning {
			t.Errorf("status %q left the screen busy", status)
		}
	}
}

func t47Flatten(cmd tea.Cmd) []tea.Cmd {
	if cmd == nil {
		return nil
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		var out []tea.Cmd
		for _, c := range b {
			out = append(out, t47Flatten(c)...)
		}
		return out
	}
	return []tea.Cmd{cmd}
}

// Every failure's error text is sanitized in the toast and in the banner.
func TestT47FailuresAreSanitized(t *testing.T) {
	d := t43Detail(t, "users", "u1", "alice", `{"username":"alice"}`, 80, 24)
	d.actRunning = true
	res := actions.Result{Status: actions.StatusPartial, Failed: []actions.Failure{{ID: "id\x1b]0;x\a1", Error: "boom\x1b[31m red\x1b]52;c;ZXZpbA==\a"}, {ID: "id2", Error: "second\nline"}}}
	cmd := d.actionDone(detailActionResultMsg{what: "Lock account", res: res, err: context.DeadlineExceeded})
	var text string
	for _, c := range t47Flatten(cmd) {
		if f, ok := c().(tui.FlashMsg); ok {
			text = f.Text
		}
	}
	banner := strings.Join(d.bannerLines(200), "\n")
	for _, s := range []string{text, banner} {
		if strings.ContainsRune(s, 0x1b) || strings.ContainsRune(s, 7) || strings.Contains(s, "ZXZpbA") && strings.Contains(s, "52;c") {
			t.Errorf("unsanitized text: %q", s)
		}
	}
	if !strings.Contains(text, "boom") || !strings.Contains(text, "second") || !strings.Contains(banner, "second") {
		t.Errorf("a failure is missing: toast %q banner %q", text, banner)
	}
}

// A failed write is an error: the server's text is shown (sanitized) and the
// screen is usable again.
func TestT47FailedRunShowsErrorAndIsNotBusy(t *testing.T) {
	te := t47Mount(t, "", true, func(te *t47Env) {
		te.Net.On("POST", "/api/systemusers/"+t36UserID+"/resetmfa", te.wire.handler(500, `{"message":"kaboom\u001b[31m"}`))
	})
	te.choose("Reset MFA")
	te.d.Key("y")
	te.d.Settle()
	v := te.d.View()
	if !strings.Contains(v, "failed") || strings.ContainsRune(v, 0x1b) || te.det.Busy() {
		t.Fatalf("failed run:\n%s", v)
	}
	if n := len(te.wire.writes()); n != 1 {
		t.Fatalf("writes = %v", te.wire.writes())
	}
}

// While the write is in flight the screen is busy and leaving is refused; the
// result then lands on the same screen.
func TestT47BusyRefusesLeaveWhileRunning(t *testing.T) {
	te := t47Mount(t, "", true, nil)
	te.choose("Reset MFA")
	te.d.Key("y")
	te.d.Collect() // the write has been sent; its completion is held
	if !te.det.Busy() || !te.det.actRunning {
		t.Fatalf("not busy while running:\n%s", te.d.View())
	}
	for _, k := range []string{"esc", "ctrl+o", "H", "q", "A", "D", "e"} {
		te.d.Key(k)
		te.d.Collect()
		te.d.Deliver(func(m tea.Msg) bool { inner, _ := uxUnwrap(m); _, ok := inner.(tui.FlashMsg); return ok })
		if !strings.Contains(te.d.View(), "user01 (user)") {
			t.Fatalf("%s left or covered the screen mid-write:\n%s", k, te.d.View())
		}
	}
	te.d.Settle() // the held completion now lands
	if te.det.Busy() || !strings.Contains(te.d.View(), "Reset MFA user01: accepted") {
		t.Fatalf("result did not land:\n%s", te.d.View())
	}
	if n := len(te.wire.writes()); n != 1 {
		t.Fatalf("writes = %v", te.wire.writes())
	}
}

// read_only (and no provider) advertise nothing and write nothing.
func TestT47ReadOnlyAndNoProviderShowNoActions(t *testing.T) {
	for name, te := range map[string]*t47Env{
		"read_only":   t47Mount(t, "read_only", true, nil),
		"no provider": t47Mount(t, "", false, nil),
	} {
		if f := t47Foot(te.d); strings.Contains(f, "A:") {
			t.Errorf("%s advertises actions: %q", name, f)
		}
		for _, b := range te.det.Bindings() {
			if b.Active() && (b.Key.Help().Desc == "actions" || strings.Contains(strings.Join(b.Key.Keys(), ","), "A") && b.Key.Help().Key == "A") {
				t.Errorf("%s: actions binding active", name)
			}
		}
		te.d.Key("A")
		te.d.Key(".")
		te.d.Settle()
		if strings.Contains(te.d.View(), "Actions for user") || len(te.wire.writes()) != 0 {
			t.Errorf("%s opened the chooser or wrote:\n%s", name, te.d.View())
		}
	}
}

// Bind needs a target: the target list opens as a picker, the review follows
// the choice, and exactly one association POST (op add) is sent.
func TestT47BindPicksTargetThenReviews(t *testing.T) {
	te := t47Mount(t, "", true, func(te *t47Env) {
		te.Net.On("GET", "/api/v2/usergroups", uxArray([]json.RawMessage{uxRaw(`{"id":"1a1a1a1a1a1a1a1a1a1a1a1a","name":"Group 01","type":"user_group"}`)}))
	})
	te.choose("Add association: User Groups")
	if v := te.d.View(); !strings.Contains(v, "Group 01") {
		t.Fatalf("no target picker:\n%s", v)
	}
	if n := len(te.wire.writes()); n != 0 {
		t.Fatalf("writes while choosing a target: %v", te.wire.writes())
	}
	te.d.Key("enter") // first group
	te.d.Settle()
	if v := te.d.View(); !strings.Contains(v, "Add association: User Groups (Group 01)") || !strings.Contains(v, "y:confirm") {
		t.Fatalf("no review after picking:\n%s", v)
	}
	te.d.Key("y")
	te.d.Settle()
	w := te.wire.writes()
	if len(w) != 1 || !strings.HasPrefix(w[0], "POST /api/v2/users/"+t36UserID+"/associations ") || !strings.Contains(w[0], `"op":"add"`) || !strings.Contains(w[0], `"id":"1a1a1a1a1a1a1a1a1a1a1a1a"`) {
		t.Fatalf("writes = %v", w)
	}
	// Cancelling the picker starts no review.
	te2 := t47Mount(t, "", true, nil)
	te2.choose("Add association: User Groups")
	te2.d.Key("esc")
	te2.d.Settle()
	if te2.det.confirming || te2.det.actPreviewing || !strings.Contains(te2.d.View(), "user01 (user)") || len(te2.wire.writes()) != 0 {
		t.Fatalf("cancelled picker:\n%s", te2.d.View())
	}
}

// D on Associations is "remove link": one association POST (op remove), never a
// DELETE of the object, and the typed phrase is kept.
func TestT47RemoveLinkOnAssociations(t *testing.T) {
	te := t47Mount(t, "", true, nil)
	te.d.Key("tab")
	te.d.Settle()
	te.d.Key("l") // Applications: a graph association, not a membership
	te.d.Settle()
	if f := t47Foot(te.d); !strings.Contains(f, "D:remove link") {
		t.Fatalf("D is not advertised as remove link: %q", f)
	}
	te.d.Key("D")
	te.d.Settle()
	v := te.d.View()
	if !strings.Contains(v, "Remove link: user user01 and applications") || !strings.Contains(v, "Type unbind user01 then enter") || strings.Contains(v, `Delete "user01"`) {
		t.Fatalf("no typed unbind review:\n%s", v)
	}
	te.d.Key("y", "enter", "y")
	te.d.Settle()
	if n := len(te.wire.writes()); n != 0 {
		t.Fatalf("wrote without the typed phrase: %v", te.wire.writes())
	}
	te.d.Key("backspace", "backspace")
	te.typeAndConfirm("unbind user01")
	w := te.wire.writes()
	if len(w) != 1 || !strings.HasPrefix(w[0], "POST /api/v2/users/"+t36UserID+"/associations ") || !strings.Contains(w[0], `"op":"remove"`) || !strings.Contains(w[0], `"type":"application"`) {
		t.Fatalf("writes = %v", w)
	}
	if te.wire.count("DELETE") != 0 {
		t.Fatal("the object was deleted")
	}
	if v := te.d.View(); !strings.Contains(v, "Remove link user01: applied") {
		t.Fatalf("result:\n%s", v)
	}
}

// Every key the action states advertise does something.
func TestT47EveryAdvertisedKeyReacts(t *testing.T) {
	mk := func(setup func(te *t47Env)) func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
		return func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			te := t47MountOn(t, e, w, h)
			setup(te)
			return te.d, te.det
		}
	}
	states := []t36State{
		{"detail with actions", 8, mk(func(te *t47Env) {})},
		{"actions chooser", 3, mk(func(te *t47Env) { te.d.Key("A") })},
		{"actions typing", 2, mk(func(te *t47Env) { te.d.Key("A", "enter"); te.d.Settle() })},
		{"actions armed", 2, mk(func(te *t47Env) { te.d.Key("A", "j", "enter"); te.d.Settle() })},
		{"remove link armed", 2, mk(func(te *t47Env) {
			te.d.Key("tab")
			te.d.Settle()
			te.d.Key("l")
			te.d.Settle()
			te.d.Key("D")
			te.d.Settle()
			te.d.Type("unbind user01")
			te.d.Key("enter")
		})},
		{"associations with remove link", 5, mk(func(te *t47Env) {
			te.d.Key("tab")
			te.d.Settle()
			te.d.Key("l")
			te.d.Settle()
		})},
	}
	for _, st := range states {
		t.Run(st.name, func(t *testing.T) {
			t36PressAll(t, st, 100, 30)
		})
	}
}

// t47MountOn is t47Mount on a caller-supplied env (the probe builds many).
func t47MountOn(t *testing.T, e *uxEnv, w, h int) *t47Env {
	t.Helper()
	te := &t47Env{uxEnv: e, wire: &t47Wire{}}
	uxSwap(t, &DetailActions, ActionsProvider)
	te.sess = session.New(session.Options{Profile: "ops", Lookup: t47Class})
	te.sess.WithActions(actions.New(te.sess, actions.Clients{V1: e.Net.V1, V2: e.Net.V2}, t47Ops()))
	id := t36UserID
	e.Net.On("PUT", "/api/systemusers/"+id, te.wire.handler(200, `{}`))
	e.Net.On("POST", "/api/systemusers/"+id+"/resetmfa", te.wire.handler(200, `{}`))
	e.Net.On("POST", "/api/systemusers/"+id+"/expire", te.wire.handler(200, `{}`))
	e.Net.On("POST", "/api/v2/users/"+id+"/associations", te.wire.handler(204, ``))
	t36Routes(e)
	entry := t26Users(e)
	te.det = NewDetailScreen(entry, id, "user01")
	te.d = t26Mount(e, NewListScreen(entry), w, h, te.sess)
	te.d.Send(tui.PushScreenMsg{Screen: te.det})
	te.d.Settle()
	return te
}
