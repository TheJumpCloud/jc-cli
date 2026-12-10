package screen

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func TestRecipeRunConfirmationAndPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		confirm    bool
		want       int32
	}{
		{"plan only", "", false, 0}, {"read only", "read_only", true, 0}, {"confirmed", "", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			orig := RecipeDispatcher
			RecipeDispatcher = func([]string) (string, error) { calls.Add(1); return "", nil }
			defer func() { RecipeDispatcher = orig }()
			r := &recipe.Recipe{Name: "test", Steps: []recipe.Step{{Name: "step", Command: "users delete bob"}}}
			s := NewRecipeRunScreen(r, nil, false)
			s.SetSession(session.New(session.Options{Profile: "test", Role: tc.role, Lookup: func(string) (string, bool) { return "destructive", true }}))
			s.Init()
			if tc.confirm {
				s.Update(tea.KeyMsg{Type: tea.KeyEnter})
			}
			if tc.want == 1 {
				// Drain the progress pipe, which deliberately blocks the executor.
				for {
					_, err := s.pipeReader.ReadString('\n')
					if err != nil {
						break
					}
				}
			}
			s.Dispose()
			if calls.Load() != tc.want {
				t.Fatalf("calls = %d, want %d", calls.Load(), tc.want)
			}
		})
	}
}

func TestRecipePlanHidesStepSecrets(t *testing.T) {
	r := &recipe.Recipe{Name: "safe", Steps: []recipe.Step{{Name: "make-user", Command: "users create bob --password hunter2 --apikey=k3y --email b@x"}}}
	s := NewRecipeRunScreen(r, nil, true)
	s.Init()
	v := s.View()
	for _, secret := range []string{"hunter2", "k3y"} {
		if strings.Contains(v, secret) {
			t.Fatalf("plan exposed %q:\n%s", secret, v)
		}
	}
	// F3: the user can see which step and which target they are confirming.
	for _, want := range []string{"make-user", "users create bob", "--password [redacted]", "--apikey=[redacted]", "--email b@x"} {
		if !strings.Contains(v, want) {
			t.Fatalf("plan missing %q:\n%s", want, v)
		}
	}
}
