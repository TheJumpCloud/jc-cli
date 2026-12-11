package cmd

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
)

func newTUICmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Launch the interactive TUI browser",
		Long:  "Launch an interactive terminal UI for browsing JumpCloud resources. Press F1 for contextual help.",
		RunE: func(cmd *cobra.Command, args []string) error {
			configureTUIAppearance()
			// Resolve terminal capabilities before Bubble Tea starts reading stdin.
			_ = lipgloss.ColorProfile()
			_ = lipgloss.HasDarkBackground()
			session := newTUISession()
			// Supported writes for the detail screens; without this no action is offered.
			installTUIActions(session)
			// ... and the detail screen's A chooser reads them through this hook.
			screen.DetailActions = screen.ActionsProvider
			entries := tui.BuildRegistry()
			home := screen.NewHomeScreen(entries)
			app := tui.NewApp(home, session)
			app.InstallGlobal(binding.Binding{Key: tui.ContractKeyMap.Dashboard, Group: "Global", Priority: 12, Enabled: app.BrowseMode, Handler: func() tea.Cmd {
				return func() tea.Msg { return tui.PushScreenMsg{Screen: screen.NewDashboardScreen()} }
			}})

			// Wire the recipe dispatcher so the Recipes screen can execute steps.
			// Use newRootCmdForRecipeStep which resets persistent-Set viper keys
			// between steps so -t in step N doesn't corrupt step N+1's output
			// format (see comments on resetViperForRecipeStep in recipe.go).
			screen.RecipeDispatcher = newTUIRecipeDispatcher(session)

			p := tea.NewProgram(app, tuiProgramOptions()...)
			// Register the program so the recipe-run goroutine can post
			// completion messages back onto the update loop.
			screen.RegisterTeaProgram(p)

			_, err := p.Run()
			return err
		},
	}
}
