package component

import (
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Severity identifies the kind of flash message.
type Severity uint8

const (
	Info Severity = iota
	Success
	Warn
	Error
)

// StatusBar renders a bounded hint or toast bar. Help hints are separated by
// two spaces and ordered from highest to lowest priority. HelpKey is the
// active binding (for example "?:help") and is retained ahead of other hints.
// Confirm suppresses live feedback while a confirmation prompt is active.
type StatusBar struct {
	Breadcrumbs          []string // compatibility for callers not yet rendering Header
	Help, HelpKey, Flash string
	Severity             Severity
	Loading, Confirm     bool
	Width                int
}

// View renders the status bar, including its top border.
func (s StatusBar) View() string {
	if s.Width <= 0 {
		return ""
	}
	text := ""
	reserved := singleLine(s.HelpKey)
	if lipgloss.Width(reserved) > s.Width {
		reserved = ""
	}
	toastWidth := s.Width
	if reserved != "" {
		toastWidth = max(0, s.Width-lipgloss.Width(reserved)-2)
	}
	if !s.Confirm && s.Flash != "" {
		text = singleLine(s.Flash)
		text = ansi.Truncate(text, toastWidth, "")
		switch s.Severity {
		case Success:
			text = style.Success.Render(text)
		case Warn:
			text = lipgloss.NewStyle().Foreground(style.ColorWarning).Render(text)
		case Error:
			text = style.Error.Render(text)
		}
	} else if !s.Confirm && s.Loading {
		text = ansi.Truncate("Loading...", toastWidth, "")
	} else {
		hints := strings.Split(s.Help, "  ")
		chosen := make([]string, 0, len(hints))
		for _, hint := range hints {
			hint = singleLine(hint)
			if hint == "" || hint == "·" || hint == reserved {
				continue
			}
			candidate := strings.Join(append(append([]string{}, chosen...), hint), "  ")
			if reserved != "" {
				candidate += "  " + reserved
			}
			if lipgloss.Width(candidate) > s.Width {
				break
			}
			chosen = append(chosen, hint)
		}
		if reserved != "" {
			chosen = append(chosen, reserved)
		}
		text = strings.Join(chosen, "  ")
	}
	if !s.Confirm && (s.Flash != "" || s.Loading) && reserved != "" {
		if text != "" {
			text += "  "
		}
		text += reserved
	}
	// Existing callers still use breadcrumbs until the shell adopts Header.
	crumbs := singleLine(strings.Join(s.Breadcrumbs, " > "))
	if crumbs != "" && lipgloss.Width(crumbs)+1+lipgloss.Width(text) <= s.Width {
		text = crumbs + strings.Repeat(" ", s.Width-lipgloss.Width(crumbs)-lipgloss.Width(text)) + text
	}
	barStyle := style.StatusBar
	if style.Plain() {
		barStyle = barStyle.BorderTop(false)
	} else if style.Glyphs().Focus == ">" {
		barStyle = barStyle.BorderStyle(lipgloss.ASCIIBorder())
	}
	return barStyle.Width(s.Width).Render(text)
}
