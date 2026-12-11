package component

import (
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
)

// BarItem represents a single bar in a horizontal bar chart.
type BarItem struct {
	Label string
	Value int
	Color lipgloss.TerminalColor
}

// BarChart renders a horizontal bar chart with labels and counts.
type BarChart struct {
	Title   string
	Items   []BarItem
	Width   int
	Focused bool
}

// View renders the bar chart.
func (b BarChart) View() string {
	if len(b.Items) == 0 {
		return ""
	}

	w := b.Width
	if w <= 0 {
		w = 30
	}

	items := make([]BarItem, len(b.Items))
	for i, it := range b.Items {
		it.Label = SanitizeTerminalText(it.Label) // labels can be device-reported
		items[i] = it
	}

	var sb strings.Builder

	// Title
	titleColor := style.ColorSecondary
	if b.Focused {
		titleColor = style.ColorHighlight
	}
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(titleColor)
	focusMarker := ""
	if b.Focused {
		focusMarker = style.Glyphs().Focus + " "
	}
	sb.WriteString(titleStyle.Render(focusMarker + SanitizeTerminalText(b.Title)))
	sb.WriteString("\n")

	// Find max value for scaling and max label width for alignment.
	maxVal := 0
	maxLabelWidth := 0
	for _, item := range items {
		if item.Value > maxVal {
			maxVal = item.Value
		}
		if len(item.Label) > maxLabelWidth {
			maxLabelWidth = len(item.Label)
		}
	}

	// Bar width = total width - label - spacing - count display
	countWidth := len(fmt.Sprintf("%d", maxVal))
	barWidth := w - maxLabelWidth - countWidth - 4 // 4 = spaces around bar
	if barWidth < 5 {
		barWidth = 5
	}

	for _, item := range items {
		color := item.Color
		if color == nil {
			color = style.ColorPrimary
		}

		label := fmt.Sprintf("%-*s", maxLabelWidth, item.Label)
		labelStyle := lipgloss.NewStyle().Foreground(style.ColorDimText)

		// Calculate filled/empty portions.
		filled := 0
		if maxVal > 0 {
			filled = (item.Value * barWidth) / maxVal
		}
		empty := barWidth - filled

		filledStyle := lipgloss.NewStyle().Foreground(color)
		emptyStyle := lipgloss.NewStyle().Foreground(style.ColorBorder)

		bar := filledStyle.Render(strings.Repeat(style.Glyphs().Filled, filled)) +
			emptyStyle.Render(strings.Repeat(style.Glyphs().Empty, empty))

		count := fmt.Sprintf("%*d", countWidth, item.Value)
		countStyle := lipgloss.NewStyle().Foreground(style.ColorText)

		sb.WriteString(labelStyle.Render(label) + " " + bar + " " + countStyle.Render(count) + "\n")
	}

	return sb.String()
}
