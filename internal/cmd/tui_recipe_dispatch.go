package cmd

import (
	"fmt"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// newTUIRecipeDispatcher runs recipe steps only after the session policy
// accepts them, and only when the literal command resolves to the same
// canonical path in the real command tree (so aliases cannot dodge the
// classification).
//
// With no argument it binds the session newTUISession built last; with none
// built the policy has no session and denies every step.
func newTUIRecipeDispatcher(explicit ...*session.Session) recipe.CommandDispatcher {
	sess := lastTUISession.Load()
	if len(explicit) > 0 {
		sess = explicit[0]
	}
	run := recipe.NewDispatcher(newRootCmdForRecipeStep)
	return func(args []string) (string, error) {
		path, err := screen.RecipeStepPolicy(sess, args)
		if err != nil {
			return "", err
		}
		c, _, ferr := NewRootCmd().Find(args)
		if ferr != nil || c == nil || c.CommandPath() != path {
			return "", fmt.Errorf("recipe step does not resolve to %s", path)
		}
		return run(args)
	}
}
