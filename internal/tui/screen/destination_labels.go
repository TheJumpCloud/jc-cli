package screen

import (
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// homeCategory is the category header without the style's top margin: Home
// spaces its categories itself, so the title no longer sits over a blank line.
var homeCategory = style.Category.UnsetMarginTop()

// ellipsis is the glyph that marks a cut name.
func ellipsis() string {
	if style.Glyphs().Focus == ">" {
		return "..."
	}
	return "…"
}

// ellipsize cuts s to w display cells, ending in an ellipsis when it was cut.
func ellipsize(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	e := ellipsis()
	if w <= lipgloss.Width(e) {
		return ansi.Truncate(s, w, "")
	}
	return ansi.Truncate(s, w, e)
}

// padTo pads s with spaces to w display cells.
func padTo(s string, w int) string {
	if n := w - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
