package screen

import (
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// SubMenuScreen shows the entries inside a grouping (e.g. Cloud Directories).
// Selecting one opens it through the same destination resolver as Home.
type SubMenuScreen struct {
	title    string
	entries  []tui.ResourceEntry
	resolver *DestinationResolver
	session  *session.Session
	cursor   int
	width    int
	height   int
	sized    bool
}

// NewSubMenuScreen creates a sub-menu screen with the given title and entries.
func NewSubMenuScreen(title string, entries []tui.ResourceEntry) *SubMenuScreen {
	return &SubMenuScreen{title: title, entries: entries, resolver: NewDestinationResolver(entries)}
}

func (s *SubMenuScreen) Title() string                 { return s.title }
func (s *SubMenuScreen) Init() tea.Cmd                 { return nil }
func (s *SubMenuScreen) SetSession(x *session.Session) { s.session = x }

func (s *SubMenuScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height, s.sized = msg.Width, msg.Height, true
	case tea.KeyMsg:
		if cmd, ok := tui.BindingMap(s.Bindings()).Dispatch(msg); ok {
			return s, cmd
		}
		switch {
		case key.Matches(msg, tui.NavKeyMap.Up):
			s.cursor = max(0, s.cursor-1)
		case key.Matches(msg, tui.NavKeyMap.Down):
			s.cursor = max(0, min(s.cursor+1, len(s.entries)-1))
		case key.Matches(msg, tui.NavKeyMap.Top):
			s.cursor = 0
		case key.Matches(msg, tui.NavKeyMap.Bottom):
			s.cursor = max(0, len(s.entries)-1)
		}
	}
	return s, nil
}

// Bindings: enter opens the focused entry; esc is the old back key, kept
// unadvertised because the shell advertises ctrl+o.
func (s *SubMenuScreen) Bindings() []binding.Binding {
	has := func() bool { return s.cursor >= 0 && s.cursor < len(s.entries) }
	return []binding.Binding{
		adv(groupNav, 90, "enter", "open", []string{"enter"}, func() tea.Cmd { return s.resolver.OpenEntry(s.entries[s.cursor]) }, has),
		hid(popCmdFn, nil, "esc"),
	}
}

func popCmdFn() tea.Cmd { return popCmd() }

func (s *SubMenuScreen) View() string {
	w := 80
	if s.width > 0 {
		w = s.width
	}
	head := []string{style.Title.Render(ellipsize(safe(s.title), w))}
	var body []string
	for i, e := range s.entries {
		body = append(body, entryRow(s.session, e, i == s.cursor, w))
	}
	foot := ""
	if s.cursor >= 0 && s.cursor < len(s.entries) {
		e := s.entries[s.cursor]
		text := safe(e.DisplayName) + ": " + safe(e.Describe())
		if entryReadOnly(s.session, e) {
			text += " Read-only."
		}
		foot = style.Hint.Render(ellipsize(text, w))
	}
	return strings.TrimRight(fitLines(s.height, s.sized, head, body, s.cursor, foot), "\n")
}
