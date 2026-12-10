package cmd

import "github.com/TheJumpCloud/jc-cli/internal/recipe"

func newTUIRecipeDispatcher() recipe.CommandDispatcher {
	return recipe.NewDispatcher(newRootCmdForRecipeStep)
}
