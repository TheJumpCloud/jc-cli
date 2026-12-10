package cmd

import tea "github.com/charmbracelet/bubbletea"

func tuiProgramOptions() []tea.ProgramOption {
	return []tea.ProgramOption{tea.WithAltScreen()}
}
