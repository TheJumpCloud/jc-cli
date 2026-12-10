package component

import (
	"strings"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Header describes the identity and navigation trail of the current session.
// OrgName must be verified by the caller; OrgID is the fallback when it is not.
type Header struct {
	Profile, OrgName, OrgID, Region, Role string
	Breadcrumbs                           []string
	Activity                              string
	Width                                 int
}

func singleLine(s string) string {
	s = ansi.Strip(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// View renders one bounded line. Identity takes priority over breadcrumbs.
func (h Header) View() string {
	if h.Width <= 0 {
		return ""
	}
	org := singleLine(h.OrgName)
	if org == "" {
		org = singleLine(h.OrgID)
	}
	if org == "" {
		org = "unknown"
	}
	profile, region := singleLine(h.Profile), singleLine(h.Region)
	if profile == "" {
		profile = "unknown"
	}
	if region == "" {
		region = "unknown"
	}
	parts := []string{"jc", profile, org, region}
	if h.Role == "read_only" {
		parts = append(parts, "READ-ONLY")
	}
	if a := singleLine(h.Activity); a != "" {
		parts = append(parts, a)
	}
	identity := strings.Join(parts, "  ")
	if lipgloss.Width(identity) >= h.Width {
		return ansi.Truncate(identity, h.Width, "")
	}
	available := h.Width - lipgloss.Width(identity) - 2
	if available <= 0 || len(h.Breadcrumbs) == 0 {
		return identity
	}
	crumbs := make([]string, 0, len(h.Breadcrumbs))
	for _, c := range h.Breadcrumbs {
		if c = singleLine(c); c != "" {
			crumbs = append(crumbs, c)
		}
	}
	if len(crumbs) == 0 {
		return identity
	}
	separator, ellipsis := " › ", "…"
	if style.Glyphs().Focus == ">" {
		separator, ellipsis = " > ", "..."
	}
	trail := strings.Join(crumbs, separator)
	for len(crumbs) > 1 && lipgloss.Width(trail) > available {
		crumbs = crumbs[1:]
		trail = ellipsis + separator + strings.Join(crumbs, separator)
	}
	if lipgloss.Width(trail) > available {
		trail = ansi.TruncateLeft(trail, available, "")
	}
	if trail == "" {
		return identity
	}
	return ansi.Truncate(identity+"  "+trail, h.Width, "")
}
