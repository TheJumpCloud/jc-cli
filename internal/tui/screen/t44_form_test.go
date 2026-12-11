package screen

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// t44Mount puts a generic form on a real App at w x h.
func t44Mount(t *testing.T, entry tui.ResourceEntry, mode string, data json.RawMessage, sess *session.Session, w, h int) (*uxEnv, *uxDriver, *FormScreen) {
	t.Helper()
	e := newUXEnv(t)
	t36Routes(e)
	e.Net.On("POST", "/api/systemusers", uxJSON(`{"_id":"new1","username":"jdoe"}`))
	e.Net.On("PUT", "/api/systemusers/"+t36UserID, uxJSON(`{"_id":"`+t36UserID+`","username":"renamed"}`))
	e.Net.On("POST", "/api/v2/identityproviders", uxJSON(`{"id":"idp1","name":"corp"}`))
	f := NewFormScreen(entry, mode, data)
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, sess)
	d.Send(tui.PushScreenMsg{Screen: f})
	d.Settle()
	return e, d, f
}

func t44Fill(f *FormScreen, vals map[string]string) {
	for i := range f.fields {
		if v, ok := vals[f.fields[i].def.Name]; ok {
			f.fields[i].input.SetValue(v)
		}
	}
}

func t44FocusedLabel(f *FormScreen) string { return f.fields[f.focusIdx].label }

// At 80x24 every field of New User and Edit User is reachable by tab and is
// visible, with its description and the footer keys, when focused (R3 N2).
func TestT44AllFieldsVisibleWhenFocused80x24(t *testing.T) {
	userJSON := json.RawMessage(`{"_id":"` + t36UserID + `","username":"user01","email":"u@example.com"}`)
	for _, mode := range []string{"create", "edit"} {
		t.Run(mode, func(t *testing.T) {
			var data json.RawMessage
			if mode == "edit" {
				data = userJSON
			}
			_, d, f := t44Mount(t, uxEntry(t, "users"), mode, data, t36WritableSession(), 80, 24)
			seen := map[int]bool{}
			for range f.fields {
				seen[f.focusIdx] = true
				f.fields[f.focusIdx].input.SetValue(f.fields[f.focusIdx].input.Value()) // no-op: keep Dirty as is
				v := d.View()
				fr := d.Frame()
				if len(fr.Dropped) > 0 || len(fr.Cut) > 0 {
					t.Fatalf("focus %q: frame clipped (dropped %v cut %v):\n%s", t44FocusedLabel(f), fr.Dropped, fr.Cut, v)
				}
				ff := f.fields[f.focusIdx]
				if !strings.Contains(v, ff.label) {
					t.Fatalf("focused field %q not visible:\n%s", ff.label, v)
				}
				if !strings.Contains(v, strings.TrimSpace(ff.def.Description)) {
					t.Fatalf("description of %q not visible:\n%s", ff.label, v)
				}
				if !strings.Contains(uxFooter(v), "ctrl+s:save") || !strings.Contains(uxFooter(v), "tab:next") {
					t.Fatalf("footer lacks the form keys: %q", uxFooter(v))
				}
				d.Key("tab")
			}
			if len(seen) != len(f.fields) {
				t.Fatalf("tab reached %d of %d fields", len(seen), len(f.fields))
			}
			if mode == "create" && f.fields[len(f.fields)-1].def.Name != "password_confirm" {
				t.Fatalf("expected password_confirm last, got %q", f.fields[len(f.fields)-1].def.Name)
			}
			// shift+tab and up walk back to the last field from the first.
			d.Key("shift+tab")
			if !strings.Contains(d.View(), f.fields[len(f.fields)-1].label) {
				t.Fatalf("shift+tab did not reach the last field:\n%s", d.View())
			}
		})
	}
}

func TestT44TitlesAndLabels(t *testing.T) {
	create := NewFormScreen(uxEntry(t, "users"), "create", nil)
	if create.Title() != "New user" {
		t.Fatalf("title %q", create.Title())
	}
	edit := NewFormScreen(uxEntry(t, "users"), "edit", json.RawMessage(`{"_id":"x","username":"jdoe\u001b]0;evil"}`))
	if edit.Title() != "Edit user jdoe" && !strings.HasPrefix(edit.Title(), "Edit user jdoe") {
		t.Fatalf("title %q", edit.Title())
	}
	if strings.ContainsRune(edit.Title(), 0x1b) {
		t.Fatalf("title carries a control sequence: %q", edit.Title())
	}
	for in, want := range map[string]string{"firstname": "First name", "jobTitle": "Job title", "enable_user_portal_multifactor": "Enable user portal multifactor", "ssoUrl": "SSO URL", "totp_enabled": "TOTP enabled"} {
		if got := humanLabel(in); got != want {
			t.Errorf("humanLabel(%q) = %q, want %q", in, got, want)
		}
	}
	// Required fields come first.
	sawOptional := false
	for _, ff := range create.fields {
		if !ff.def.Required {
			sawOptional = true
		} else if sawOptional {
			t.Fatalf("required field %q after an optional one", ff.def.Name)
		}
	}
	// Fields the form cannot edit are counted with the CLI path.
	if n := create.complexNote(); !strings.Contains(n, "4 fields not editable here") || !strings.Contains(n, "jc users create") {
		t.Fatalf("complex note %q", n)
	}
}

// Apps: the connector name cannot change, so the edit form does not offer it.
func TestT44AppsEditOmitsImmutableName(t *testing.T) {
	entry := uxEntry(t, "apps")
	edit := NewFormScreen(entry, "edit", json.RawMessage(`{"_id":"a1","name":"slack","displayLabel":"Slack"}`))
	for _, ff := range edit.fields {
		if ff.def.Name == "name" {
			t.Fatal("apps edit form offers the immutable name field")
		}
	}
	create := NewFormScreen(entry, "create", nil)
	found := false
	for _, ff := range create.fields {
		found = found || ff.def.Name == "name"
	}
	if !found {
		t.Fatal("apps create form must still offer name")
	}
}

// ---- validation -----------------------------------------------------------

func t44IntUsers() tui.ResourceEntry {
	e := testUserEntry()
	fields := append([]schema.FieldDef(nil), e.Schema.Fields...)
	fields = append(fields,
		schema.FieldDef{Name: "age", Type: "int", Description: "Age in years"},
		schema.FieldDef{Name: "level", Type: "int", Description: "Level"},
		schema.FieldDef{Name: "tier", Type: "string", Description: "Tier (GOLD, SILVER, BRONZE)"})
	e.Schema.Fields = fields
	return e
}

func TestT44ValidationAggregatesThreeProblems(t *testing.T) {
	_, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	d.Key("ctrl+s")
	v := d.View()
	if !strings.Contains(v, "2 problems to fix") {
		t.Fatalf("username+email missing should be 2 problems:\n%s", v)
	}
	t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com", "password": "abc", "password_confirm": "abd"})
	d.Key("ctrl+s")
	if v := d.View(); !strings.Contains(v, "1 problem to fix") || !strings.Contains(v, "does not match Password") {
		t.Fatalf("mismatch:\n%s", v)
	}
	// three at once, none of them first-error-only
	t44Fill(f, map[string]string{"username": "", "email": "", "password": "abc", "password_confirm": "zzz"})
	d.Key("ctrl+s")
	v = d.View()
	for _, want := range []string{"3 problems to fix", "Username is required", "Email is required", "Confirm password does not match Password"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if t44FocusedLabel(f) != "Username" {
		t.Fatalf("first error not focused: %q", t44FocusedLabel(f))
	}
	if t26Writes(f2e(d)) != 0 {
		t.Fatal("invalid form wrote")
	}
}

func f2e(d *uxDriver) *uxEnv { return d.env }

func TestT44BadIntsAndPasswordMismatchTogether(t *testing.T) {
	e, d, f := t44Mount(t, t44IntUsers(), "create", nil, t36WritableSession(), 100, 40)
	t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com", "age": "x1", "level": "2.5", "tier": "PLATINUM", "password": "abc", "password_confirm": "abd"})
	d.Key("ctrl+s")
	v := d.View()
	for _, want := range []string{"4 problems to fix", "Age must be a whole number", "Level must be a whole number", "Tier must be one of GOLD, SILVER, BRONZE", "does not match Password"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if t26Writes(e) != 0 {
		t.Fatal("invalid form wrote")
	}
	// Fix the ints and the enum (case-insensitive); the pair problem stays alone.
	t44Fill(f, map[string]string{"age": "30", "level": "2", "tier": "gold"})
	d.Key("ctrl+s")
	if v := d.View(); !strings.Contains(v, "1 problem to fix") {
		t.Fatalf("expected one remaining problem:\n%s", v)
	}
}

// Leaving a field revalidates it: the error appears, and clears once fixed.
func TestT44RevalidatesOnFieldExit(t *testing.T) {
	_, d, f := t44Mount(t, t44IntUsers(), "create", nil, t36WritableSession(), 100, 40)
	idx := map[string]int{}
	for i, ff := range f.fields {
		idx[ff.def.Name] = i
	}
	f.focusField(idx["age"])
	d.Type("x")
	d.Key("tab")
	if f.problems[idx["age"]] == "" {
		t.Fatal("bad int not flagged on exit")
	}
	d.Key("shift+tab", "backspace")
	d.Type("7")
	d.Key("tab")
	if f.problems[idx["age"]] != "" {
		t.Fatalf("fixed int still flagged: %q", f.problems[idx["age"]])
	}
	// The password mismatch is raised on leaving the confirmation, not while typing the password.
	f.focusField(idx["password"])
	d.Type("abc")
	d.Key("tab")
	if len(f.problems) != 0 {
		t.Fatalf("premature problems: %v", f.problems)
	}
	d.Type("abd")
	d.Key("tab")
	if f.problems[idx["password_confirm"]] == "" {
		t.Fatal("mismatch not flagged on leaving the confirmation")
	}
}

// ---- keys -----------------------------------------------------------------

func TestT44JKAreTextAndNeverNavigate(t *testing.T) {
	_, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	d.Type("jkjk")
	if f.focusIdx != 0 || f.fields[0].input.Value() != "jkjk" {
		t.Fatalf("j/k navigated or were lost: idx=%d value=%q", f.focusIdx, f.fields[0].input.Value())
	}
	for i, ff := range f.fields {
		if ff.def.Type == "bool" {
			f.focusField(i)
			break
		}
	}
	at := f.focusIdx
	d.Type("jk")
	if f.focusIdx != at {
		t.Fatal("j/k navigated on a bool field")
	}
}

// R3 B1: a real terminal sends space as KeySpace; bools toggle on it and on arrows.
func TestT44BoolSpaceArrows(t *testing.T) {
	_, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	for i, ff := range f.fields {
		if ff.def.Type == "bool" {
			f.focusField(i)
			break
		}
	}
	ff := &f.fields[f.focusIdx]
	for _, k := range []string{"space", "right", "left", "space"} {
		before := ff.boolVal
		d.Key(k)
		if ff.boolVal == before {
			t.Fatalf("%s did not toggle", k)
		}
	}
	if !ff.boolTouched {
		t.Fatal("toggle not recorded")
	}
	// Space is a literal space in a text field.
	f.focusField(0)
	d.Type("a")
	d.Key("space")
	d.Type("b")
	if got := f.fields[0].input.Value(); got != "a b" {
		t.Fatalf("space in text = %q", got)
	}
}

func TestT44EnterOnLastAndCtrlSValidateAndPlan(t *testing.T) {
	for _, key := range []string{"ctrl+s", "enter"} {
		t.Run(key, func(t *testing.T) {
			e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
			t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com"})
			if key == "enter" {
				d.Key("enter") // not the last field: moves on
				if f.confirm != nil || f.focusIdx != 1 {
					t.Fatalf("enter on a middle field must only move (idx %d)", f.focusIdx)
				}
				f.focusField(len(f.fields) - 1)
			}
			d.Key(key)
			if v := d.View(); !strings.Contains(v, "y: confirm") || !strings.Contains(v, "jdoe") {
				t.Fatalf("no plan after %s:\n%s", key, v)
			}
			if t26Writes(e) != 0 {
				t.Fatal("plan wrote")
			}
		})
	}
	// Enter on the last field with a problem reports it and does not plan.
	_, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	f.focusField(len(f.fields) - 1)
	d.Key("enter")
	if v := d.View(); !strings.Contains(v, "problems to fix") || f.confirm != nil {
		t.Fatalf("enter on last did not validate:\n%s", v)
	}
}

// F1 opens help over a typing field without losing a typed '?'.
func TestT44F1WhileTypingKeepsQuestionMark(t *testing.T) {
	_, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	d.Type("a?")
	d.Key("f1")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Keyboard Shortcuts") || !strings.Contains(v, "ctrl+s") {
		t.Fatalf("F1 did not open help with the form keys:\n%s", v)
	}
	d.Key("esc")
	d.Settle()
	if got := f.fields[0].input.Value(); got != "a?" {
		t.Fatalf("typed text %q, want a?", got)
	}
	d.Type("q")
	if d.Quit() || f.fields[0].input.Value() != "a?q" {
		t.Fatal("q must be literal in a form field")
	}
}

// ---- leave, dirty, busy ---------------------------------------------------

func TestT44DiscardConfirmation(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+o"} {
		t.Run(k, func(t *testing.T) {
			e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
			d.Type("jdoe")
			d.Key(k)
			if v := d.View(); !strings.Contains(v, "Discard changes?") || !f.Confirming() {
				t.Fatalf("no discard question:\n%s", v)
			}
			d.Key("n")
			d.Settle()
			if f.Confirming() || f.fields[0].input.Value() != "jdoe" {
				t.Fatal("n must keep the draft")
			}
			d.Key(k, "y")
			d.Settle()
			if strings.Contains(d.View(), "New user") {
				t.Fatalf("y did not discard:\n%s", d.View())
			}
			if t26Writes(e) != 0 {
				t.Fatal("discard wrote")
			}
		})
	}
	// A clean form leaves at once.
	_, d, _ := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	d.Key("esc")
	d.Settle()
	if strings.Contains(d.View(), "New user") {
		t.Fatal("clean form did not leave on esc")
	}
}

// A covered, edited form is still protected from ctrl+o / H by the shell veto.
func TestT44ShellLeaveVetoWhenEdited(t *testing.T) {
	_, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	d.Type("jdoe")
	if !f.Dirty() {
		t.Fatal("not dirty")
	}
	d.Send(tui.PushScreenMsg{Screen: t36Dash{}})
	d.Settle()
	d.Key("H")
	d.Settle()
	if !strings.Contains(d.View(), "dashboard stand-in") {
		t.Fatalf("H left an edited form:\n%s", d.View())
	}
}

// R3 F1: q (and every leave key) is refused while a save is in flight.
func TestT44BusyRefusesLeaveDuringSubmit(t *testing.T) {
	for _, k := range []string{"q", "ctrl+o", "H", "esc"} {
		t.Run(k, func(t *testing.T) {
			e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
			t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com"})
			d.Key("ctrl+s", "y")
			d.Collect() // the POST went out; its result stays held
			if !f.Busy() || t26Writes(e) != 1 {
				t.Fatalf("setup: busy=%v writes=%d\n%s", f.Busy(), t26Writes(e), d.View())
			}
			d.Key(k)
			d.Collect()
			d.Deliver(uxNavOnly)
			if d.Quit() || !strings.Contains(d.View(), "Saving") {
				t.Fatalf("%s left a form with a save in flight:\n%s", k, d.View())
			}
			d.DeliverAll()
			d.Settle()
			if strings.Contains(d.View(), "Saving") {
				t.Fatalf("result did not land:\n%s", d.View())
			}
		})
	}
}

// ---- plan, secrets, zero-write paths -------------------------------------

func TestT44PlanNeverShowsPasswordAndNamesChanges(t *testing.T) {
	const pw = "S3cret-pw!zq"
	e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com", "password": pw, "password_confirm": pw, "department": "Eng"})
	d.Key("ctrl+s")
	v := d.View()
	if strings.Contains(v, pw) {
		t.Fatalf("password in the plan render:\n%s", v)
	}
	for _, want := range []string{"jdoe", "department", "Eng", "password: changed (hidden)"} {
		if !strings.Contains(v, want) {
			t.Fatalf("plan lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "password_confirm") {
		t.Fatalf("confirmation field leaked into the plan:\n%s", v)
	}
	d.Key("y")
	d.Settle()
	if t26Writes(e) != 1 {
		t.Fatalf("writes = %d", t26Writes(e))
	}
}

// Secrets are passed to NewAction by schema, including where a body transform
// moves them (identity-providers nests clientSecret under oidc).
func TestT44SensitivePathsFollowTheBodyTransform(t *testing.T) {
	f := NewFormScreen(uxEntry(t, "identity-providers"), "create", nil)
	paths := f.sensitivePaths()
	has := func(p string) bool {
		for _, x := range paths {
			if x == p {
				return true
			}
		}
		return false
	}
	if !has("clientSecret") || !has("oidc.clientSecret") {
		t.Fatalf("sensitive paths %v", paths)
	}
	uf := NewFormScreen(uxEntry(t, "users"), "create", nil)
	if p := uf.sensitivePaths(); !(len(p) == 2 && p[0] == "password" && p[1] == "password_confirm") {
		t.Fatalf("users create sensitive paths %v", p)
	}
	// The secret is masked on screen too.
	for _, ff := range f.fields {
		if ff.def.Name == "clientSecret" && ff.input.EchoMode == 0 {
			t.Fatal("clientSecret is echoed")
		}
	}
	const secret = "idp-s3cr3t-value"
	e, d, f2 := t44Mount(t, uxEntry(t, "identity-providers"), "create", nil, t36WritableSession(), 100, 40)
	t44Fill(f2, map[string]string{"name": "corp", "type": "oidc", "clientId": "cid", "url": "https://idp.example.com", "clientSecret": secret})
	d.Key("ctrl+s")
	if v := d.View(); strings.Contains(v, secret) || !strings.Contains(v, "y: confirm") {
		t.Fatalf("plan:\n%s", v)
	}
	if t26Writes(e) != 0 {
		t.Fatal("plan wrote")
	}
}

// read_only, dismissing the plan and an unchanged edit all produce zero writes.
func TestT44ZeroWritePaths(t *testing.T) {
	userJSON := json.RawMessage(`{"_id":"` + t36UserID + `","username":"user01","email":"u@example.com"}`)
	t.Run("read_only", func(t *testing.T) {
		e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t26Session("read_only"), 100, 40)
		t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com"})
		if strings.Contains(uxFooter(d.View()), "ctrl+s:save") {
			t.Fatalf("read_only footer advertises save: %q", uxFooter(d.View()))
		}
		d.Key("ctrl+s", "y")
		d.Settle()
		if t26Writes(e) != 0 || f.Confirming() || !strings.Contains(d.View(), "Write blocked") {
			t.Fatalf("read_only form:\n%s", d.View())
		}
	})
	t.Run("dismiss", func(t *testing.T) {
		e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
		t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com"})
		d.Key("ctrl+s", "n", "y")
		d.Settle()
		d.Key("ctrl+s", "esc", "y")
		d.Settle()
		if t26Writes(e) != 0 {
			t.Fatal("dismissed plan wrote")
		}
	})
	t.Run("capital Y never confirms", func(t *testing.T) {
		e, d, f := t44Mount(t, uxEntry(t, "users"), "edit", userJSON, t36WritableSession(), 100, 40)
		t44Fill(f, map[string]string{"username": "renamed"})
		d.Key("ctrl+s", "Y")
		d.Settle()
		if t26Writes(e) != 0 || !f.Confirming() {
			t.Fatalf("Y acted on the plan (writes=%d):\n%s", t26Writes(e), d.View())
		}
		d.Key("y")
		d.Settle()
		if t26Writes(e) != 1 {
			t.Fatalf("lowercase y wrote %d, want 1", t26Writes(e))
		}
	})
	t.Run("capital Y never discards", func(t *testing.T) {
		_, d, f := t44Mount(t, uxEntry(t, "users"), "edit", userJSON, t36WritableSession(), 100, 40)
		t44Fill(f, map[string]string{"username": "renamed"})
		d.Key("esc", "Y")
		d.Settle()
		if !f.Dirty() || !f.Confirming() {
			t.Fatalf("Y discarded a dirty form:\n%s", d.View())
		}
	})
	t.Run("unchanged", func(t *testing.T) {
		e, d, _ := t44Mount(t, uxEntry(t, "users"), "edit", userJSON, t36WritableSession(), 100, 40)
		d.Key("ctrl+s")
		d.Settle()
		if t26Writes(e) != 0 || strings.Contains(d.View(), "y: confirm") {
			t.Fatalf("unchanged edit:\n%s", d.View())
		}
		if !strings.Contains(strings.Join(e.Log.Entries(), "\n"), "No changes to save") {
			t.Fatalf("no 'No changes' flash: %v", e.Log.Entries())
		}
	})
	t.Run("edit after plan", func(t *testing.T) {
		e, d, f := t44Mount(t, uxEntry(t, "users"), "edit", userJSON, t36WritableSession(), 100, 40)
		t44Fill(f, map[string]string{"username": "renamed"})
		d.Key("ctrl+s")
		t44Fill(f, map[string]string{"username": "swapped after review"})
		d.Key("y")
		d.Settle()
		if t26Writes(e) != 0 || !strings.Contains(d.View(), "changed after the plan") {
			t.Fatalf("edit after plan:\n%s", d.View())
		}
	})
}

func TestT44SuccessNamesTheObject(t *testing.T) {
	e, d, f := t44Mount(t, uxEntry(t, "users"), "create", nil, t36WritableSession(), 100, 40)
	t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com"})
	d.Key("ctrl+s", "y")
	d.Settle()
	if t26Writes(e) != 1 || !strings.Contains(strings.Join(e.Log.Entries(), "\n"), `flash "Created user jdoe"`) {
		t.Fatalf("flash not naming the object: %v", e.Log.Entries())
	}
	// Edit names the object too.
	userJSON := json.RawMessage(`{"_id":"` + t36UserID + `","username":"user01","email":"u@example.com"}`)
	e, d, f = t44Mount(t, uxEntry(t, "users"), "edit", userJSON, t36WritableSession(), 100, 40)
	t44Fill(f, map[string]string{"username": "renamed"})
	d.Key("ctrl+s", "y")
	d.Settle()
	if !strings.Contains(strings.Join(e.Log.Entries(), "\n"), `flash "Updated user renamed"`) {
		t.Fatalf("flash not naming the object: %v", e.Log.Entries())
	}
}

// Tenant text in the form is sanitized: titles, errors and the plan.
func TestT44Sanitizes(t *testing.T) {
	f := NewFormScreen(testIPListEntry(), "edit", json.RawMessage(`{"id":"abc123","name":"Evil\u001b]0;pwned\u0007Name"}`))
	f.SetSession(workflowTestSession())
	f.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	f.Update(fetch.MutationResultMsg{Generation: 0, Err: fmt.Errorf("boom \x1b]8;;http://x\x07 tail")})
	f.err = safe("boom \x1b]8;;http://x\x07 tail")
	f.fields[0].input.SetValue("Renamed")
	f.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	v := f.View()
	if strings.ContainsRune(v, 0x1b) || strings.ContainsRune(v, 0x07) {
		t.Fatalf("control sequence in the form view: %q", v)
	}
	if strings.ContainsRune(f.Title(), 0x1b) {
		t.Fatalf("title: %q", f.Title())
	}
	bidi := NewFormScreen(testIPListEntry(), "edit", json.RawMessage("{\"id\":\"abc123\",\"name\":\"evil\\u202egnp.exe\"}"))
	for _, r := range bidi.fields[0].input.Value() + bidi.Title() {
		if r == 0x202e {
			t.Fatal("bidi override survives in the form")
		}
	}
}

// Every advertised form key reacts, in each form mode.
func TestT44BindingsPerMode(t *testing.T) {
	mk := func(sess *session.Session) *FormScreen {
		f := NewFormScreen(uxEntry(t, "users"), "create", nil)
		f.SetSession(sess)
		f.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		return f
	}
	keysOf := func(f *FormScreen) map[string]bool {
		out := map[string]bool{}
		for _, b := range f.Bindings() {
			if h := b.Key.Help(); b.Active() && h.Key != "" && h.Desc != "" {
				out[h.Key] = true
			}
		}
		return out
	}
	f := mk(workflowTestSession())
	for _, k := range []string{"ctrl+s", "tab", "shift+tab", "enter", "esc"} {
		if !keysOf(f)[k] {
			t.Errorf("editing mode does not advertise %q: %v", k, keysOf(f))
		}
	}
	if keysOf(f)["space"] {
		t.Error("space advertised on a text field")
	}
	for k := range keysOf(f) {
		if k == "j" || k == "k" || strings.Contains(k, "j/k") {
			t.Errorf("j/k advertised: %q", k)
		}
	}
	for i, ff := range f.fields {
		if ff.def.Type == "bool" {
			f.focusField(i)
			break
		}
	}
	if !keysOf(f)["space"] {
		t.Error("space not advertised on a bool field")
	}
	if ro := keysOf(mk(t26Session("read_only"))); ro["ctrl+s"] {
		t.Error("read_only form advertises ctrl+s")
	}
	f.confirm = nil
	t44Fill(f, map[string]string{"username": "u"})
	f.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if k := keysOf(f); !k["y"] || !k["n/esc"] || k["tab"] {
		t.Errorf("confirm mode keys %v", k)
	}
	f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if f.Confirming() {
		t.Error("n did not close the discard question")
	}
	f.submitting = true
	if len(keysOf(f)) != 0 || f.TextInputActive() || !f.Busy() {
		t.Error("submitting mode must advertise nothing and report busy")
	}
}

// A tiny terminal still shows the focused field.
func TestT44TinyTerminalKeepsFocus(t *testing.T) {
	f := NewFormScreen(uxEntry(t, "users"), "create", nil)
	for _, h := range []int{6, 8, 10, 14} {
		f.Update(tea.WindowSizeMsg{Width: 60, Height: h})
		for range f.fields {
			v := f.View()
			if n := strings.Count(v, "\n") + 1; n > h {
				t.Fatalf("height %d: view has %d lines:\n%s", h, n, v)
			}
			if !strings.Contains(v, f.fields[f.focusIdx].label) {
				t.Fatalf("height %d: focused %q not visible:\n%s", h, f.fields[f.focusIdx].label, v)
			}
			f.Update(tea.KeyMsg{Type: tea.KeyTab})
		}
	}
}

// t44States are the generic form's modes for the advertised-key probe.
func t44States() []t36State {
	userJSON := json.RawMessage(`{"_id":"` + t36UserID + `","username":"user01","email":"u@example.com"}`)
	form := func(mode string, data json.RawMessage, sess func() *session.Session, setup func(*FormScreen, *uxDriver)) func(*uxEnv, int, int) (*uxDriver, tui.Screen) {
		return func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			e.Net.On("POST", "/api/systemusers", uxJSON(`{"_id":"new1","username":"jdoe"}`))
			e.Net.On("PUT", "/api/systemusers/"+t36UserID, uxJSON(`{"_id":"`+t36UserID+`","username":"renamed"}`))
			f := NewFormScreen(uxEntry(e.t, "users"), mode, data)
			d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, sess())
			d.Send(tui.PushScreenMsg{Screen: f})
			d.Settle()
			if setup != nil {
				setup(f, d)
			}
			return d, f
		}
	}
	rw := t36WritableSession
	ro := func() *session.Session { return t26Session("read_only") }
	boolFocus := func(f *FormScreen, d *uxDriver) {
		for i, ff := range f.fields {
			if ff.def.Type == "bool" {
				f.focusField(i)
				return
			}
		}
	}
	return []t36State{
		{"form create text field", 5, form("create", nil, rw, nil)},
		{"form create bool field", 6, form("create", nil, rw, boolFocus)},
		{"form create with problems", 5, form("create", nil, rw, func(f *FormScreen, d *uxDriver) {
			d.Key("ctrl+s")
			t44Fill(f, map[string]string{"username": "jdoe"}) // so ctrl+s has a changed result to show
		})},
		{"form create plan", 2, form("create", nil, rw, func(f *FormScreen, d *uxDriver) {
			t44Fill(f, map[string]string{"username": "jdoe", "email": "j@example.com"})
			d.Key("ctrl+s")
		})},
		{"form edit dirty", 5, form("edit", userJSON, rw, func(f *FormScreen, d *uxDriver) { d.Type("x") })},
		{"form discard question", 2, form("create", nil, rw, func(f *FormScreen, d *uxDriver) { d.Type("x"); d.Key("esc") })},
		{"form read_only", 4, form("create", nil, ro, nil)},
	}
}

// Extends TestUXT36EveryAdvertisedKeyReacts to the form states, at both sizes.
func TestUXT36EveryAdvertisedKeyReactsForms(t *testing.T) {
	for _, st := range t44States() {
		for _, size := range [][2]int{{80, 24}, {100, 30}} {
			t.Run(fmt.Sprintf("%s/%dx%d", st.name, size[0], size[1]), func(t *testing.T) {
				keys := t36PressAll(t, st, size[0], size[1])
				t.Logf("pressed %v", keys)
			})
		}
	}
}
