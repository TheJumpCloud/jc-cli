package screen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func t26Session(role string) *session.Session {
	return session.New(session.Options{Profile: "reader", Role: role, Lookup: func(string) (string, bool) { return "mutating", true }})
}

// t26Mount mounts root under a real App that carries sess, like `jc tui`.
func t26Mount(e *uxEnv, root tui.Screen, w, h int, sess *session.Session) *uxDriver {
	e.injectFetcher(root)
	app := tui.NewApp(root, sess)
	app.NewHelpScreen = func() tui.Screen { return NewHelpScreen() }
	d := &uxDriver{t: e.t, env: e, app: app}
	d.add(app.Init())
	d.Resize(w, h)
	d.Settle()
	return d
}

func t26Users(e *uxEnv) tui.ResourceEntry {
	rows := uxUsers(3)
	e.Net.On("GET", "/api/systemusers", uxV1Results(rows))
	e.Net.On("GET", "/api/systemusers/5f1b2c3d4e5f6a7b8c000001", uxJSON(string(rows[0])))
	return tui.RegistryByKey()["users"]
}

func t26Writes(e *uxEnv) int {
	n := 0
	for _, l := range e.Log.Entries() {
		if strings.HasPrefix(l, "net POST") || strings.HasPrefix(l, "net PUT") || strings.HasPrefix(l, "net DELETE") {
			n++
		}
	}
	return n
}

func t26Foot(d *uxDriver) string { return uxFooter(d.View()) }

func TestT26ReadOnlyUsersListAndDetail(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		e := newUXEnv(t)
		entry := t26Users(e)
		d := t26Mount(e, NewListScreen(entry), size[0], size[1], t26Session("read_only"))

		if f := t26Foot(d); strings.Contains(f, "n:new") {
			t.Fatalf("read_only list footer advertises a write: %q", f)
		}
		d.Key("n")
		d.Settle()
		if v := d.View(); !strings.Contains(v, `Write blocked by profile "reader"`) || strings.Contains(v, "New Users") {
			t.Fatalf("n should warn naming the profile and stay on the list:\n%s", v)
		}
		d.Key("y") // local op still works
		d.Settle()
		if len(e.Clipboard) != 1 {
			t.Fatalf("copy id must still work, clipboard=%v", e.Clipboard)
		}

		d = t26Mount(e, NewListScreen(entry), size[0], size[1], t26Session("read_only"))
		d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, "5f1b2c3d4e5f6a7b8c000001", "user01")})
		d.Settle()
		e.Clipboard = nil
		if f := t26Foot(d); strings.Contains(f, "e:edit") || strings.Contains(f, "D:delete") || !strings.Contains(f, "y:copy id") {
			t.Fatalf("read_only detail footer wrong: %q", f)
		}
		for _, r := range uxProbeHints(e, func(e *uxEnv, w, h int) *uxDriver {
			d := t26Mount(e, NewListScreen(entry), w, h, t26Session("read_only"))
			d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, "5f1b2c3d4e5f6a7b8c000001", "user01")})
			d.Settle()
			return d
		}, size[0], size[1]) {
			if r.Key == "e" || r.Key == "D" {
				t.Errorf("write key %q advertised under read_only", r.Key)
			}
		}
		for _, k := range []string{"D", "e", "E"} {
			d.Key(k)
			d.Settle()
			v := d.View()
			if !strings.Contains(v, `Write blocked by profile "reader"`) || strings.Contains(v, "Delete ") || strings.Contains(v, "Edit Users") {
				t.Fatalf("%s should warn and do nothing:\n%s", k, v)
			}
		}
		e.Clipboard = nil
		d.Key("y")
		d.Key("ctrl+e", "j") // export JSON to clipboard is local
		d.Settle()
		if len(e.Clipboard) != 2 {
			t.Errorf("copy and clipboard export must still work, clipboard=%d", len(e.Clipboard))
		}
		if n := t26Writes(e); n != 0 {
			t.Fatalf("read_only performed %d writes", n)
		}
	}
}

func TestT26ReadOnlyWindowsMDMForm(t *testing.T) {
	e := newUXEnv(t)
	s := NewWindowsMDMOMAURIFormScreen(draftWith(testCSPSettings()[0]))
	d := t26Mount(e, s, 100, 30, t26Session("read_only"))

	if v := d.View(); strings.Contains(v, "Ctrl-S") {
		t.Fatalf("read_only form advertises submit:\n%s", v)
	}
	d.Key("ctrl+s")
	d.Settle()
	if s.stage != mdmFormStageEdit {
		t.Fatalf("ctrl+s left the edit stage under read_only: %v", s.stage)
	}
	if v := d.View(); !strings.Contains(v, `Write blocked by profile "reader"`) {
		t.Fatalf("expected a warning naming the profile:\n%s", v)
	}
	if n := t26Writes(e); n != 0 {
		t.Fatalf("read_only performed %d writes", n)
	}

	// A writable session still gets the hint and the preview.
	e2 := newUXEnv(t)
	s2 := NewWindowsMDMOMAURIFormScreen(draftWith(testCSPSettings()[0]))
	d2 := t26Mount(e2, s2, 100, 30, t26Session(""))
	if !strings.Contains(d2.View(), "Ctrl-S submit") {
		t.Fatal("writable session lost the submit hint")
	}
	d2.Key("ctrl+s")
	if s2.stage != mdmFormStagePreview {
		t.Fatalf("writable ctrl+s should preview, stage=%v", s2.stage)
	}
	if !s2.Confirming() {
		t.Fatal("preview is a confirm state")
	}
}

func TestT26DetailDeletePromptSurvivesFlash(t *testing.T) {
	e := newUXEnv(t)
	entry := t26Users(e)
	d := t26Mount(e, NewListScreen(entry), 80, 24, t26Session(""))
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, "5f1b2c3d4e5f6a7b8c000001", "user01")})
	d.Settle()
	d.Key("D")
	prompt := `Delete "user01"`
	if !strings.Contains(d.View(), prompt) {
		t.Fatalf("no delete prompt:\n%s", d.View())
	}
	d.Send(tui.FlashMsg{Text: "Copied: elsewhere"})
	v := d.View()
	if !strings.Contains(v, prompt) || strings.Contains(v, "Copied: elsewhere") {
		t.Fatalf("flash must not cover the prompt:\n%s", v)
	}
	if f := t26Foot(d); !strings.Contains(f, "esc:cancel") {
		t.Fatalf("confirm footer should offer cancel: %q", f)
	}
	if n := len(strings.Split(v, "\n")); n > 24 {
		t.Fatalf("view is %d lines at 80x24", n)
	}
	// Typing a name with q and ? must not quit or open help.
	d.Type("q?")
	if d.Quit() || !strings.Contains(d.View(), "Type user01 then enter (2 characters)") {
		t.Fatalf("typed name was intercepted:\n%s", d.View())
	}
	d.Key("esc")
	if !strings.Contains(d.View(), "Copied: elsewhere") {
		t.Fatalf("toast should appear after the prompt closes:\n%s", d.View())
	}
}

func TestT26PasswordPolicyKnownSize(t *testing.T) {
	lines := []string{"a", "b", "c", "d"}
	if got := renderWindowedSized(lines, 0, 0, 4, false); got != strings.Join(lines, "\n") {
		t.Errorf("unknown size should window to the default budget, got %q", got)
	}
	if got := renderWindowedSized(lines, 0, 0, 4, true); got != "" {
		t.Errorf("known zero height must render nothing, got %q", got)
	}
	if got := renderWindowedSized(lines, 3, 6, 4, true); !strings.HasSuffix(got, "\nd") {
		t.Errorf("tiny known height must keep the focus visible, got %q", got)
	}
	if got := renderWindowed(lines, 0, 0, 4); got != strings.Join(lines, "\n") {
		t.Errorf("legacy zero height keeps meaning unknown, got %q", got)
	}

	s := NewPasswordPolicyScreen()
	s.stage = ppStageEdit
	s.policy, s.original = map[string]any{}, map[string]any{}
	for i := 0; i < 30; i++ {
		s.rows = append(s.rows, passwordPolicyField{Label: fmt.Sprintf("row%02d", i), Key: fmt.Sprintf("k%d", i), Bool: true})
	}
	if v := s.View(); !strings.Contains(v, "row00") || strings.Contains(v, "row29") {
		t.Errorf("no size yet: expected default windowing:\n%s", v)
	}
	s.Update(tea.WindowSizeMsg{Width: 80, Height: 3})
	if v := s.View(); strings.Contains(v, "row0") {
		t.Errorf("known height 3 cannot hold rows:\n%s", v)
	}
}

func TestT26ConfirmingStates(t *testing.T) {
	ds := NewDeviceSettingsScreen()
	pp := NewPasswordPolicyScreen()
	wf := &WorkflowAuthoringScreen{}
	ap := NewAppleMDMPayloadsAuthoringScreen(apple_mdm.Payload{})
	for name, tc := range map[string]struct {
		c   tui.ConfirmingScreen
		set func(bool)
	}{
		"device settings": {ds, func(on bool) { ds.stage = map[bool]deviceSettingsStage{true: dsStageConfirm, false: dsStageBrowse}[on] }},
		"password policy": {pp, func(on bool) { pp.stage = map[bool]ppStage{true: ppStageConfirm, false: ppStageEdit}[on] }},
		"workflow": {wf, func(on bool) {
			wf.stage = map[bool]wfAuthorStage{true: wfAuthorStageConfirmRisk, false: wfAuthorStageReview}[on]
		}},
		"apple authoring": {ap, func(on bool) {
			ap.stage = map[bool]applePolicyAuthorStage{true: authorStagePreview, false: authorStageName}[on]
		}},
	} {
		tc.set(false)
		if tc.c.Confirming() {
			t.Errorf("%s: confirming while browsing", name)
		}
		tc.set(true)
		if !tc.c.Confirming() {
			t.Errorf("%s: not confirming at its plan stage", name)
		}
	}
}
