package screen

import (
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
)

func TestRoutingRealRecipeCompletionWhileCovered(t *testing.T) {
	run := NewRecipeRunScreen(&recipe.Recipe{Name: "test"}, nil, false)
	app := tui.NewApp(run)
	app.Update(tui.PushScreenMsg{Screen: NewHelpScreen()})
	app.Update(run.scope.Wrap(recipeDoneMsg{result: &recipe.ExecutionResult{}}))
	if !run.done {
		t.Fatal("completion not delivered to covered recipe")
	}
	app.Update(tui.PopScreenMsg{})
	if !run.done {
		t.Fatal("completion lost after reveal")
	}
}
