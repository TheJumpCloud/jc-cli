package tui

import (
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
)

type busyScreen struct {
	mockScreen
	busy bool
	body string
}

func (b *busyScreen) Update(tea.Msg) (tea.Model, tea.Cmd) { return b, nil }
func (b *busyScreen) Busy() bool                          { return b.busy }
func (b *busyScreen) View() string                        { return b.body }

// F9: the header activity indicator follows the top screen's Busy().
func TestT36HeaderActivityFollowsBusy(t *testing.T) {
	s := &busyScreen{mockScreen: mockScreen{title: "Users"}}
	a := NewApp(&mockScreen{title: "Home"})
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	a.Update(PushScreenMsg{Screen: s})
	head := func() string { return strings.Split(a.View(), "\n")[0] }
	if strings.Contains(head(), "Loading") {
		t.Fatalf("idle screen shows activity: %q", head())
	}
	s.busy = true
	if !strings.Contains(head(), "Loading...") {
		t.Fatalf("busy screen must light the header: %q", head())
	}
	s.busy = false
	if strings.Contains(head(), "Loading") {
		t.Fatalf("activity must clear: %q", head())
	}
}

// A busy screen that is only reading must not trap the user; one that is not safe to leave does.
type readerScreen struct{ busyScreen }

func (r *readerScreen) Update(tea.Msg) (tea.Model, tea.Cmd) { return r, nil }
func (*readerScreen) SafeToLeave() bool                     { return true }

func TestT36BusyLeaveRules(t *testing.T) {
	for _, tc := range []struct {
		name  string
		s     Screen
		leave bool
	}{
		{"read in flight", &readerScreen{busyScreen{mockScreen: mockScreen{title: "R"}, busy: true}}, true},
		{"work in flight", &busyScreen{mockScreen: mockScreen{title: "W"}, busy: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp(&mockScreen{title: "Home"})
			a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			a.Update(PushScreenMsg{Screen: tc.s})
			if got := a.canLeave(); got != tc.leave {
				t.Fatalf("canLeave = %v, want %v", got, tc.leave)
			}
		})
	}
}

func nonASCII(s string) []rune {
	var out []rune
	for _, r := range s {
		if r > unicode.MaxASCII {
			out = append(out, r)
		}
	}
	return out
}

// F10: in ASCII and plain modes the shell chrome (header, breadcrumbs, rule,
// hints) has no non-ASCII rune. The body here is ASCII, so any hit is chrome.
func TestT36ChromeIsASCIIInASCIIAndPlain(t *testing.T) {
	for _, mode := range []string{"ascii", "plain"} {
		t.Run(mode, func(t *testing.T) {
			style.SetASCII(mode == "ascii")
			style.SetPlain(mode == "plain")
			t.Cleanup(func() { style.SetASCII(false); style.SetPlain(false) })
			sess := session.New(session.Options{Profile: "prod", OrgID: "org", Role: "read_only", Hosts: api.ResolvedHosts{Region: "eu"}})
			a := NewApp(&mockScreen{title: "Home"}, sess)
			a.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
			for _, title := range []string{"Users", "A rather long second level title", "Detail of something"} {
				a.Update(PushScreenMsg{Screen: &mockScreen{title: title}})
			}
			a.Update(FlashMsg{Text: "toast"})
			if bad := nonASCII(a.View()); len(bad) != 0 {
				t.Fatalf("non-ASCII chrome %q in:\n%s", string(bad), a.View())
			}
		})
	}
	// Control: the default profile does use box art, so the check above has teeth.
	a := NewApp(&mockScreen{title: "Home"})
	a.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	a.Update(PushScreenMsg{Screen: &mockScreen{title: "Users"}})
	if len(nonASCII(a.View())) == 0 {
		t.Skip("default profile is ASCII in this environment (NO_COLOR/JC_TUI_ASCII)")
	}
}

// F15: an overflowing body is clamped to the space between header and footer,
// so the header identity and the footer stay on screen and no line exceeds the width.
func TestT36BodyClampKeepsChrome(t *testing.T) {
	var lines []string
	for i := 0; i < 80; i++ {
		lines = append(lines, strings.Repeat("x", 200))
	}
	sess := session.New(session.Options{Profile: "prod", Role: "read_only"})
	a := NewApp(&mockScreen{title: "Home"}, sess)
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	a.Update(PushScreenMsg{Screen: &busyScreen{mockScreen: mockScreen{title: "Big"}, body: strings.Join(lines, "\n")}})
	out := strings.Split(a.View(), "\n")
	if len(out) > 24 {
		t.Fatalf("view is %d lines at height 24", len(out))
	}
	if !strings.Contains(out[0], "prod") || !strings.Contains(out[0], "READ-ONLY") {
		t.Fatalf("header scrolled off: %q", out[0])
	}
	if !strings.Contains(out[len(out)-1], "F1:help") {
		t.Fatalf("footer scrolled off: %q", out[len(out)-1])
	}
	for i, l := range out {
		if w := len([]rune(l)); w > 80 {
			t.Fatalf("line %d is %d cells wide", i, w)
		}
	}
}

// F7: lipgloss resolves the colour profile and background by querying the
// terminal. That query must happen before Bubble Tea owns stdin, or it races
// the input reader. There is no PTY in tests, so this pins the order in the
// launcher source: priming precedes the session, the program and its Run.
// shortcut: source-order check, not a PTY run; replace with a pty test if one is added.
func TestT36TerminalQueriesPrecedeProgramStart(t *testing.T) {
	b, err := os.ReadFile("../cmd/tui.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	at := func(s string) int {
		i := strings.Index(src, s)
		if i < 0 {
			t.Fatalf("cmd/tui.go lacks %q", s)
		}
		return i
	}
	profile, dark := at("lipgloss.ColorProfile()"), at("lipgloss.HasDarkBackground()")
	program, run := at("tea.NewProgram("), at("p.Run()")
	if !(profile < program && dark < program && program < run) {
		t.Fatal("terminal background/profile queries must run before tea.NewProgram and Run")
	}
	if at("configureTUIAppearance()") > profile {
		t.Fatal("appearance config (plain/ASCII) must be applied before priming the profile")
	}
}
