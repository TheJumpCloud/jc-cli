package component

import (
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
)

// ProgressRing renders a single-metric progress bar with percentage.
type ProgressRing struct {
	Title   string
	Current int
	Total   int
	Color   lipgloss.TerminalColor
	Width   int
	Focused bool
}

// View renders the progress indicator.
func (p ProgressRing) View() string {
	w := p.Width
	if w <= 0 {
		w = 30
	}

	color := p.Color
	if color == nil {
		color = style.ColorSuccess
	}

	var sb strings.Builder

	// Title
	titleColor := style.ColorSecondary
	if p.Focused {
		titleColor = style.ColorHighlight
	}
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(titleColor)
	focusMarker := ""
	if p.Focused {
		focusMarker = style.Glyphs().Focus + " "
	}
	sb.WriteString(titleStyle.Render(focusMarker + SanitizeTerminalText(p.Title)))
	sb.WriteString("\n")

	// Percentage line
	pct := 0
	if p.Total > 0 {
		pct = (p.Current * 100) / p.Total
	}

	pctStyle := lipgloss.NewStyle().Bold(true).Foreground(color)
	dimStyle := lipgloss.NewStyle().Foreground(style.ColorDimText)
	sb.WriteString(pctStyle.Render(fmt.Sprintf("%s %d%%", style.Glyphs().Metric, pct)))
	sb.WriteString(dimStyle.Render(fmt.Sprintf(" enrolled")))
	sb.WriteString("\n")

	// Progress bar
	barWidth := w - 8 // space for "[", "]", " X/Y"
	if barWidth < 5 {
		barWidth = 5
	}

	filled := 0
	if p.Total > 0 {
		filled = (p.Current * barWidth) / p.Total
	}
	empty := barWidth - filled

	filledStyle := lipgloss.NewStyle().Foreground(color)
	emptyStyle := lipgloss.NewStyle().Foreground(style.ColorBorder)

	bar := "[" +
		filledStyle.Render(strings.Repeat(style.Glyphs().Filled, filled)) +
		emptyStyle.Render(strings.Repeat(style.Glyphs().Empty, empty)) +
		"]"

	ratio := fmt.Sprintf(" %d/%d", p.Current, p.Total)
	sb.WriteString(bar + dimStyle.Render(ratio) + "\n")

	return sb.String()
}
