package component

import (
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// HelpGroup contains the active bindings for one section, in display order.
type HelpGroup struct {
	Title    string
	Bindings []key.Binding
}

// HelpModal renders contextual help within Width by Height terminal cells.
// The caller owns opening, closing, and collecting enabled bindings.
type HelpModal struct {
	Width, Height int
	Groups        []HelpGroup
	offset        int
}

// Update scrolls the help content. Closing the modal is handled by its owner.
func (h *HelpModal) Update(msg tea.KeyMsg) {
	switch msg.String() {
	case "up", "k":
		h.offset--
	case "down", "j":
		h.offset++
	case "pgup":
		h.offset -= max(1, h.Height-4)
	case "pgdown":
		h.offset += max(1, h.Height-4)
	case "home":
		h.offset = 0
	case "end":
		h.offset = len(h.lines())
	}
	h.clamp()
}

func (h *HelpModal) lines() []string {
	var lines []string
	for _, group := range h.Groups {
		var entries []string
		for _, b := range group.Bindings {
			if !b.Enabled() {
				continue
			}
			help := b.Help()
			if help.Key == "" || help.Desc == "" {
				continue
			}
			entries = append(entries, "  "+SanitizeTerminalText(help.Key)+"  "+SanitizeTerminalText(help.Desc))
		}
		if len(entries) == 0 {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, SanitizeTerminalText(group.Title))
		lines = append(lines, entries...)
	}
	return lines
}

func (h *HelpModal) dimensions() (int, int) {
	return min(max(0, h.Width), 64), min(max(0, h.Height), 20)
}

func (h *HelpModal) clamp() {
	_, height := h.dimensions()
	h.offset = min(max(0, h.offset), max(0, len(h.lines())-max(0, height-2)))
}

// View returns a centered rectangle bounded by the supplied dimensions.
func (h *HelpModal) View() string {
	width, height := h.dimensions()
	if width == 0 || height == 0 {
		return ""
	}
	h.clamp()
	lines := h.lines()
	var visible []string
	visible = append(visible, style.Title.Render(ansi.Truncate("Keyboard Shortcuts", width, "")))
	bodyHeight := max(0, height-2)
	for i := h.offset; i < len(lines) && i < h.offset+bodyHeight; i++ {
		visible = append(visible, ansi.Truncate(lines[i], width, ""))
	}
	for len(visible) < height-1 {
		visible = append(visible, "")
	}
	if height > 1 {
		// Scrolling is only offered when there is something to scroll to.
		hint := "Esc: close"
		if len(lines) > bodyHeight {
			hint += "  Up/Down: scroll"
		}
		visible = append(visible, ansi.Truncate(hint, width, ""))
	}
	return lipgloss.Place(h.Width, h.Height, lipgloss.Center, lipgloss.Center, strings.Join(visible, "\n"))
}
