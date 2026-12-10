package cmd

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

func recipeTestSession(role string) *session.Session {
	return session.New(session.Options{Profile: "p", Role: role, Lookup: tuiCommandClass})
}

// Every built-in recipe step, with ordinary flags, passes the policy and resolves to its canonical path.
func TestBuiltInRecipeStepsPassPolicy(t *testing.T) {
	recipes, err := recipe.LoadBuiltIn()
	if err != nil || len(recipes) == 0 {
		t.Fatalf("load: %v", err)
	}
	sess := recipeTestSession("")
	for _, r := range recipes {
		params := map[string]string{}
		for _, p := range r.Parameters {
			if p.Required && p.Default == "" {
				params[p.Name] = "x"
			}
		}
		plans, err := r.Plan(params)
		if err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
		for _, p := range plans {
			args := recipe.ParseCommandArgs(p.Command)
			path, err := screen.RecipeStepPolicy(sess, args)
			if err != nil {
				t.Errorf("%s/%s (%q): %v", r.Name, p.Name, p.Command, err)
				continue
			}
			if c, _, ferr := NewRootCmd().Find(args); ferr != nil || c.CommandPath() != path {
				t.Errorf("%s/%s: %q does not resolve to %s", r.Name, p.Name, p.Command, path)
			}
		}
	}
}

func TestTUIRecipeDispatcherDeniesIdentityFlagsAndWrites(t *testing.T) {
	for _, tc := range []struct{ role, cmd, want string }{
		{"", "users list --org other", "--org"},
		{"", "users list --api-key k", "--api-key"},
		{"", "users list --region eu", "--region"},
		{"", "users list --region=eu", "--region"},
		{"read_only", "users delete bob --force", "does not permit"},
		{"", "no-such-command", "not a recognized"},
		{"", "auth login", "cannot run"},
	} {
		_, err := newTUIRecipeDispatcher(recipeTestSession(tc.role))(recipe.ParseCommandArgs(tc.cmd))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q (role %q): err = %v, want containing %q", tc.cmd, tc.role, err, tc.want)
		}
	}
	// No session: fail closed.
	lastTUISession.Store(nil)
	if _, err := newTUIRecipeDispatcher()([]string{"users", "list"}); err == nil {
		t.Error("dispatcher without a session must deny")
	}
}

// The policy's view of a step must agree with how cobra really parses it.
func TestRecipeStepPolicyMatchesCobraParsing(t *testing.T) {
	sess := recipeTestSession("")
	for _, tc := range []struct {
		cmd       string
		wantAllow bool
		orgSet    bool // cobra would really set --org / --api-key for this step
	}{
		{"users list -o table", true, false},
		{"users get alice -o table --fields username", true, false},
		{"-o table users list", false, false}, // cobra resolves it; policy requires command first
		{"users list --org evil", false, true},
		{"users list --fields -- --org evil", false, true}, // "--" swallowed as --fields' value
		{"users list -- --api-key evil", false, false},     // positional for cobra, denied conservatively
	} {
		args := recipe.ParseCommandArgs(tc.cmd)
		_, perr := screen.RecipeStepPolicy(sess, args)
		if (perr == nil) != tc.wantAllow {
			t.Errorf("%q: policy err = %v, wantAllow %v", tc.cmd, perr, tc.wantAllow)
		}
		root := NewRootCmd()
		c, rest, err := root.Find(args)
		if err != nil || c.CommandPath() != "jc users list" && c.CommandPath() != "jc users get" {
			t.Fatalf("%q: cobra resolved %v (%v)", tc.cmd, c, err)
		}
		if err := c.ParseFlags(rest); err != nil {
			t.Fatalf("%q: parse: %v", tc.cmd, err)
		}
		changed := c.Flags().Changed("org") || c.Flags().Changed("api-key")
		if changed != tc.orgSet {
			t.Errorf("%q: cobra identity flag set = %v, want %v", tc.cmd, changed, tc.orgSet)
		}
		if changed && perr == nil {
			t.Errorf("%q: cobra sets an identity flag but the policy allowed it", tc.cmd)
		}
	}
}
