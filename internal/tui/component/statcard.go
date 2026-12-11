package component

import (
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
)

// StatCard renders a bordered card with a label and a value.
type StatCard struct {
	Label    string
	Value    string
	Color    lipgloss.TerminalColor
	Width    int
	Selected bool
}

// View renders the stat card as a bordered box.
func (s StatCard) View() string {
	w := s.Width
	if w <= 0 {
		w = 20
	}

	color := s.Color
	if color == nil {
		color = style.ColorPrimary
	}

	labelStyle := lipgloss.NewStyle().
		Foreground(style.ColorDimText)

	valueStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(color)

	label := SanitizeTerminalText(s.Label)
	if s.Selected {
		label = style.Glyphs().Selected + " " + label
	}
	content := labelStyle.Render(label) + "\n" + valueStyle.Render(SanitizeTerminalText(s.Value))
	if style.Plain() || style.Glyphs().Filled == "#" {
		return lipgloss.NewStyle().Width(w).Render(content)
	}

	borderStyle := lipgloss.RoundedBorder()
	if s.Selected {
		borderStyle = lipgloss.DoubleBorder()
	}

	box := lipgloss.NewStyle().
		BorderStyle(borderStyle).
		BorderForeground(color).
		Padding(0, 1).
		Width(w - 2). // account for border
		Render(content)

	return box
}
