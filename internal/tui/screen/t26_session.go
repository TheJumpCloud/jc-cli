package screen

import (
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// writable reports whether write hints and write keys are offered. Server-side
// policy is still enforced by session.Check; this only keeps the UI honest.
func writable(s *session.Session) bool { return s.Writable() }

// registryWriteAvailable checks the same path and policy used at execution.
func registryWriteAvailable(s *session.Session, e tui.ResourceEntry, verb string) bool {
	path := e.WritePath(verb)
	class, ok := s.Class(strings.Join(path, " "))
	if !ok || (class != "mutating" && class != "destructive") {
		return false
	}
	return s.Check(session.NewAction(path, []string{"preview"}, []byte("{}"))) == nil
}

// ifWritable returns hint only when write keys are offered.
func ifWritable(s *session.Session, hint string) string {
	if writable(s) {
		return hint
	}
	return ""
}

// writeBlockedFlash warns that a write key was refused, naming the profile.
func writeBlockedFlash(s *session.Session, why string) tea.Cmd {
	text := "Write blocked: no session attached"
	if s != nil {
		text = fmt.Sprintf("Write blocked by profile %q", s.Profile())
		if s.Role() != "" {
			text += fmt.Sprintf(" (role %s)", s.Role())
		}
	}
	if why != "" {
		text += ": " + why
	}
	return func() tea.Msg { return tui.FlashMsg{Text: text, Severity: component.Warn} }
}

// renderWindowedSized is renderWindowed with an explicit known-size flag:
// known=false means no size has arrived (window to the default budget), while
// a known height that cannot hold the chrome renders nothing.
func renderWindowedSized(lines []string, focusLine, height, chromeLines int, known bool) string {
	budget := 0
	if known {
		if budget = height - chromeLines; budget <= 0 {
			return ""
		}
	}
	return strings.Join(windowLines(lines, focusLine, budget), "\n")
}
