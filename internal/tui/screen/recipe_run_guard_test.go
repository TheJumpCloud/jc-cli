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
	r := &recipe.Recipe{Name: "safe", Steps: []recipe.Step{{Name: "password-secret", Command: "users create --password password-secret"}}}
	s := NewRecipeRunScreen(r, nil, true)
	s.Init()
	if strings.Contains(s.View(), "password-secret") {
		t.Fatal("plan exposed secret")
	}
}
