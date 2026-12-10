package cmd

import (
	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/spf13/viper"
)

// configureTUIAppearance must run once before constructing TUI screens.
func configureTUIAppearance() {
	plain := viper.GetBool("tui.plain")
	style.SetPlain(plain)
	noColor := plain || config.NoColor()
	style.SetASCII(noColor)
	if noColor {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
}
