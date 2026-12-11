package component

import (
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// PlanView renders a bounded plan; Offset scrolls the details, never the target
// or decision line. Width and Height are the total available cell dimensions.
type PlanView struct {
	Details               session.Details
	Width, Height, Offset int
	Decision              string
}

func (v PlanView) View() string {
	if v.Width <= 0 || v.Height <= 0 {
		return ""
	}
	d := v.Details
	border := !style.Plain() && style.Glyphs().Focus != ">" && v.Width >= 4 && v.Height >= 4
	width, height := v.Width, v.Height
	if border {
		width -= 2
		height -= 2
	}
	// Sanitize each field, then compose: an unterminated escape in one field
	// must not swallow the trusted text beside it.
	clip := func(s string) string { return ansi.Truncate(s, width, "") }
	field := singleLine
	var pinned, lines []string
	if d.Class == "local" {
		// A local confirmation (discard, overwrite) has no target, org or count.
		pinned = []string{clip(field(d.Verb))}
	} else {
		var targets []string
		for _, t := range d.Targets {
			targets = append(targets, field(t))
		}
		joined := strings.Join(targets, ", ")
		if joined == "" {
			joined = "unknown"
		}
		pinned = []string{clip(fmt.Sprintf("Target: %s | Org: %s | Count: %d", joined, field(d.Org), len(d.Targets)))}
		if d.Class == "destructive" && height > 2 {
			pinned = append(pinned, clip("WARNING: Destructive action"))
		}
		lines = []string{fmt.Sprintf("%s (%s)", field(d.Verb), field(d.Class)), "Command: " + field(d.Command)}
		for i, id := range d.Targets {
			lines = append(lines, fmt.Sprintf("%s %d: %s", style.Glyphs().Selected, i+1, field(id)))
		}
		for _, l := range d.Diff {
			lines = append(lines, field(l))
		}
	}
	budget := height - len(pinned) - 1
	if budget < 0 {
		budget = 0
	}
	offset := v.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(lines)-budget {
		offset = len(lines) - budget
	}
	if offset < 0 {
		offset = 0
	}
	out := append([]string{}, pinned...)
	for _, line := range lines[offset:min(len(lines), offset+budget)] {
		out = append(out, clip(line))
	}
	if len(out) < height {
		out = append(out, clip(field(v.Decision)))
	}
	content := strings.Join(out, "\n")
	if border {
		color := style.ColorBorder
		if d.Class == "destructive" {
			color = style.ColorError
		}
		content = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(color).Width(width).Render(content)
	}
	return content
}
