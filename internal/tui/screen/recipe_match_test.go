package screen

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func matchSession(role string, extra map[string]string) *session.Session {
	classes := map[string]string{
		"jc recipe run": "destructive", "jc users create": "mutating", "jc groups add-member": "mutating",
		"jc users get": "read-only", "jc users list": "read-only", "jc users groups": "read-only",
		"jc search systems": "read-only", "jc users delete": "destructive",
	}
	for k, v := range extra {
		classes[k] = v
	}
	return session.New(session.Options{Profile: "p", Role: role, Lookup: func(p string) (string, bool) { c, ok := classes[p]; return c, ok }})
}

// runRecipeScreen confirms the plan and waits for the run to finish. It returns every dispatched command.
func runRecipeScreen(t *testing.T, rec *recipe.Recipe, params map[string]string, sess *session.Session, out func(args []string) string) (*RecipeRunScreen, [][]string) {
	t.Helper()
	var mu sync.Mutex
	var seen [][]string
	uxSwap[recipe.CommandDispatcher](t, &RecipeDispatcher, func(a []string) (string, error) {
		mu.Lock()
		seen = append(seen, append([]string(nil), a...))
		mu.Unlock()
		return out(a), nil
	})
	s := NewRecipeRunScreen(rec, params, false)
	s.SetSession(sess)
	t.Cleanup(s.Dispose)
	s.Init()
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if s.pipeReader != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				if _, err := s.pipeReader.ReadString('\n'); err != nil {
					return
				}
			}
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("run did not finish")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return s, seen
}

func builtinRecipe(t *testing.T, name string) *recipe.Recipe {
	t.Helper()
	all, err := recipe.LoadBuiltIn()
	if err != nil {
		t.Fatal(err)
	}
	r := recipe.FindByName(all, name)
	if r == nil {
		t.Fatalf("no builtin %s", name)
	}
	return r
}

func join(c [][]string) []string {
	var o []string
	for _, a := range c {
		o = append(o, strings.Join(a, " "))
	}
	return o
}

func TestRecipeCapturedStepsRunFully_OnboardUser(t *testing.T) {
	params := map[string]string{"username": "u", "email": "e@x", "firstname": "f", "lastname": "l", "group": "Eng"}
	s, seen := runRecipeScreen(t, builtinRecipe(t, "onboard-user"), params, matchSession("", nil), func([]string) string { return "usr123\n" })
	want := []string{
		"users create --username u --email e@x --firstname f --lastname l --ids",
		"groups add-member Eng --user usr123",
		"users get usr123",
	}
	got := join(seen)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("dispatched %q, want %q (err %q)", got, want, s.err)
	}
	// The plan shows the capture as a slot, not as <no value>.
	if strings.Contains(s.planText, "<no value>") || !strings.Contains(s.planText, "--user {user_id}") {
		t.Fatalf("plan text:\n%s", s.planText)
	}
}

func TestRecipeCapturedStepsRunFully_OffboardingAuditReadOnlyProfile(t *testing.T) {
	// F4 as well: every step is read-only, so a read_only profile may run it.
	s, seen := runRecipeScreen(t, builtinRecipe(t, "offboarding-audit"), map[string]string{"user": "alice"},
		matchSession("read_only", nil), func(a []string) string { return "uid9\n" })
	got := join(seen)
	if len(got) != 4 || got[2] != "search systems --filter primarySystemUser.id=uid9 --fields hostname,displayName,os,lastContact" {
		t.Fatalf("dispatched %q (err %q)", got, s.err)
	}
}

func TestRecipeReadOnlyProfileRuns_MFAEnforcementCheck(t *testing.T) {
	s, seen := runRecipeScreen(t, builtinRecipe(t, "mfa-enforcement-check"), nil, matchSession("read_only", nil), func([]string) string { return "" })
	if len(seen) != 1 || s.err != "" {
		t.Fatalf("dispatched %q err %q", join(seen), s.err)
	}
}

func TestRecipeReadOnlyProfileRefusesAnyWriteStepUpfront(t *testing.T) {
	rec := &recipe.Recipe{Name: "mixed", Steps: []recipe.Step{{Name: "a", Command: "users list"}, {Name: "b", Command: "users create --username x"}}}
	s, seen := runRecipeScreen(t, rec, nil, matchSession("read_only", nil), func([]string) string { return "" })
	if len(seen) != 0 || !s.done || !strings.Contains(s.err, "step 2") {
		t.Fatalf("dispatched %q err %q", join(seen), s.err)
	}
}

func TestRecipeCaptureCannotInject(t *testing.T) {
	rec := &recipe.Recipe{Name: "inject", Steps: []recipe.Step{
		{Name: "make", Command: "users list --ids", Capture: "id"},
		{Name: "use", Command: "users get {{ .id }} --ids"},
	}}
	for _, tc := range []struct{ name, captured string }{
		{"extra flag after value", "bob --org evil"},
		{"flag as whole argument", "--org=evil"},
		{"harmless-looking flag as whole argument", "--force"},
		{"empty", ""},
		{"never captured marker", "<no value>"},
		{"control character", "bob\nrm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, seen := runRecipeScreen(t, rec, nil, matchSession("", nil), func(a []string) string { return tc.captured })
			if len(seen) != 1 {
				t.Fatalf("dispatched %q, want only the capturing step", join(seen))
			}
		})
	}
	t.Run("ordinary value fills the slot", func(t *testing.T) {
		_, seen := runRecipeScreen(t, rec, nil, matchSession("", nil), func([]string) string { return "bob\n" })
		if got := join(seen); len(got) != 2 || got[1] != "users get bob --ids" {
			t.Fatalf("dispatched %q", got)
		}
	})
}

func TestRecipeCaptureCannotChangeCommandPath(t *testing.T) {
	rec := &recipe.Recipe{Name: "path", Steps: []recipe.Step{
		{Name: "make", Command: "users list --ids", Capture: "x"},
		{Name: "use", Command: "users list {{ .x }}"},
	}}
	sess := matchSession("", map[string]string{"jc users list delete": "destructive"})
	_, seen := runRecipeScreen(t, rec, nil, sess, func([]string) string { return "delete" })
	if len(seen) != 1 {
		t.Fatalf("dispatched %q: the captured value changed the command path", join(seen))
	}
}

func TestRecipeNonMatchableRefusedWithZeroDispatches(t *testing.T) {
	capture := recipe.Step{Name: "make", Command: "users list --ids", Capture: "id"}
	for _, tc := range []struct {
		name, want string
		step       recipe.Step
	}{
		{"capture in when", "when condition", recipe.Step{Name: "use", Command: "users get bob", When: "{{ .id }}"}},
		{"capture in command path", "command", recipe.Step{Name: "use", Command: "users {{ .id }} bob"}},
		{"capture in flag name", "flag name", recipe.Step{Name: "use", Command: "users get bob --{{ .id }}"}},
		{"capture in conditional", "in advance", recipe.Step{Name: "use", Command: "users get bob{{ if .id }} --ids{{ end }}"}},
		{"capture piped", "in advance", recipe.Step{Name: "use", Command: "users get {{ printf \"%s\" .id }}"}},
		{"data map reached via dot", "in advance", recipe.Step{Name: "use", Command: "users get {{ index . \"id\" }}"}},
		{"two captures in one argument", "two captured", recipe.Step{Name: "use", Command: "users get {{ .id }}{{ .id }}"}},
		{"capture shadows a parameter", "parameter", recipe.Step{Name: "use", Command: "users get {{ .id }}"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recipe.Recipe{Name: "bad", Steps: []recipe.Step{capture, tc.step}}
			if tc.name == "capture shadows a parameter" {
				rec.Parameters = []recipe.Parameter{{Name: "id", Default: "d"}}
			}
			s, seen := runRecipeScreen(t, rec, nil, matchSession("", nil), func([]string) string { return "bob" })
			if len(seen) != 0 || !s.done || !strings.Contains(s.err, tc.want) || s.pipeReader != nil {
				t.Fatalf("dispatched %q, started=%v, err %q (want %q)", join(seen), s.pipeReader != nil, s.err, tc.want)
			}
		})
	}
}

func TestRecipeStepsMustRunInPlanOrder(t *testing.T) {
	rec := &recipe.Recipe{Name: "order", Steps: []recipe.Step{{Name: "a", Command: "users list"}, {Name: "b", Command: "users get bob"}}}
	s := NewRecipeRunScreen(rec, nil, false)
	s.SetSession(matchSession("", nil))
	t.Cleanup(s.Dispose)
	s.Init()
	d := s.guardDispatcher(func([]string) (string, error) { return "", nil })
	if _, err := d([]string{"users", "get", "bob"}); err == nil {
		t.Fatal("step 2 ran as step 1")
	}
}
