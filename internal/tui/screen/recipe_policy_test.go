package screen

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func recipePolicySession(role string) *session.Session {
	classes := map[string]string{
		"jc users list": "read-only", "jc users get": "read-only", "jc users create": "mutating",
		"jc users delete": "destructive", "jc auth login": "internal", "jc multi": "destructive",
		"jc recipe run": "destructive",
	}
	return session.New(session.Options{Profile: "p", Role: role, Lookup: func(p string) (string, bool) { c, ok := classes[p]; return c, ok }})
}

func TestRecipeStepPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, role, cmd string
		wantErr         string // "" = allowed
	}{
		{"output flag", "", "users list -o table", ""},
		{"fields filter", "", "users list --fields a,b --filter department:eq:X", ""},
		{"positional then flags", "", "users get alice --ids", ""},
		{"force on permitted write", "", "users delete bob --force", ""},
		{"org", "", "users list --org prod", "--org"},
		{"org equals", "", "users list --org=prod", "--org"},
		{"api key", "", "users list --api-key abc", "--api-key"},
		{"region", "", "users list --region eu", "--region"},
		{"profile", "", "users list --profile x", "--profile"},
		{"host override", "", "users list --api-base-url=http://evil", "--api-base-url"},
		{"after terminator still denied", "", "users list -- --org evil", "--org"},
		{"swallowed terminator", "", "users list --fields -- --org evil", "--org"},
		{"output before command", "", "-o json users list", "not a recognized"},
		{"output after args", "", "users get alice -o table", ""},
		{"leading flag", "", "--org prod users list", "not a recognized"},
		{"unknown command", "", "nothing here", "not a recognized"},
		{"internal denied", "", "auth login", "cannot run"},
		{"multi denied", "", "multi --profiles a -- users list", "--profiles"},
		{"nested recipe denied", "", "recipe run x", "cannot run"},
		{"read only allows read", "read_only", "users list", ""},
		{"read only denies mutating", "read_only", "users create --username x", "does not permit"},
		{"read only denies destructive", "read_only", "users delete bob", "does not permit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RecipeStepPolicy(recipePolicySession(tc.role), recipe.ParseCommandArgs(tc.cmd))
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected denial: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
	if _, err := RecipeStepPolicy(nil, []string{"users", "list"}); err == nil {
		t.Fatal("nil session must fail closed")
	}
	if _, err := RecipeStepPolicy(session.New(session.Options{Lookup: func(string) (string, bool) { return "read-only", true }}), []string{"users", "list"}); err == nil {
		t.Fatal("empty profile must fail closed")
	}
}

// A confirmed recipe with ordinary flags runs; one carrying --org never reaches the dispatcher.
func TestRecipeRunFlagPolicyEndToEnd(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want int32
	}{{"users list -o table --fields username", 1}, {"users list --org other", 0}} {
		var calls atomic.Int32
		orig := RecipeDispatcher
		RecipeDispatcher = func([]string) (string, error) { calls.Add(1); return "", nil }
		s := NewRecipeRunScreen(&recipe.Recipe{Name: "t", Steps: []recipe.Step{{Name: "s", Command: tc.cmd}}}, nil, false)
		s.SetSession(recipePolicySession(""))
		s.Init()
		if tc.want == 0 { // refused upfront: nothing may start
			if !strings.Contains(s.err, "--org") || !s.done {
				t.Fatalf("%q: not refused at Init: err=%q", tc.cmd, s.err)
			}
		}
		s.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if s.pipeReader == nil {
			s.Dispose()
			RecipeDispatcher = orig
			if tc.want != 0 {
				t.Fatalf("%q: did not start", tc.cmd)
			}
			continue
		}
		for { // drain progress so the executor can finish
			if _, err := s.pipeReader.ReadString('\n'); err != nil {
				break
			}
		}
		deadline := time.Now().Add(2 * time.Second)
		for calls.Load() != tc.want && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		s.Dispose()
		RecipeDispatcher = orig
		if calls.Load() != tc.want {
			t.Fatalf("%q: calls = %d, want %d", tc.cmd, calls.Load(), tc.want)
		}
	}
}

// Dispose must return while a step is still running, and no later step may start.
func TestRecipeDisposeDoesNotBlock(t *testing.T) {
	r := &recipe.Recipe{Name: "t", Steps: []recipe.Step{{Name: "a", Command: "users list"}, {Name: "b", Command: "users list --ids"}}}
	s := NewRecipeRunScreen(r, nil, false)
	s.SetSession(recipePolicySession(""))
	s.Init()
	entered, never, execDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(never)
	var calls atomic.Int32
	dispatch := s.guardDispatcher(func([]string) (string, error) {
		calls.Add(1)
		close(entered)
		<-never // an in-flight step that does not return
		return "", nil
	})
	go func() { defer close(execDone); _, _ = r.Execute(dispatch, nil, discardWriter{}) }()
	<-entered
	disposed := make(chan struct{})
	go func() { s.Dispose(); close(disposed) }()
	select {
	case <-disposed:
	case <-time.After(2 * time.Second):
		t.Fatal("Dispose blocked on an in-flight step")
	}
	select {
	case <-execDone:
	case <-time.After(2 * time.Second):
		t.Fatal("executor did not stop after Dispose")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	if _, err := dispatch([]string{"users", "list"}); err == nil {
		t.Fatal("step started after Dispose")
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

// A step reserved before Dispose whose goroutine is scheduled after it must not call the dispatcher.
func TestRecipeDisposeBeforeScheduledStepStarts(t *testing.T) {
	r := &recipe.Recipe{Name: "t", Steps: []recipe.Step{{Name: "a", Command: "users list"}}}
	s := NewRecipeRunScreen(r, nil, false)
	s.SetSession(recipePolicySession(""))
	s.Init()
	reserved, proceed := make(chan struct{}), make(chan struct{})
	s.beforeStart = func() { close(reserved); <-proceed }
	var calls atomic.Int32
	dispatch := s.guardDispatcher(func([]string) (string, error) { calls.Add(1); return "", nil })
	errc := make(chan error, 1)
	go func() { _, err := dispatch([]string{"users", "list"}); errc <- err }()
	<-reserved
	s.Dispose()
	close(proceed)
	if err := <-errc; err == nil {
		t.Fatal("step reported success after Dispose")
	}
	time.Sleep(10 * time.Millisecond) // let a wrongly started goroutine reach the dispatcher
	if calls.Load() != 0 {
		t.Fatalf("dispatcher called %d times after Dispose", calls.Load())
	}
}
