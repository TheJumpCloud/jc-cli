package screen

import (
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
)

// Binding groups shown in the help modal.
const (
	groupNav = "Navigate"
	groupAct = "Actions"
)

// adv is a binding that is advertised in the footer and help. helpKey is the
// text shown; keys are what actually dispatches it.
func adv(group string, pri int, helpKey, desc string, keys []string, h func() tea.Cmd, enabled func() bool) binding.Binding {
	return binding.Binding{Key: key.NewBinding(key.WithKeys(keys...), key.WithHelp(helpKey, desc)), Handler: h, Enabled: enabled, Group: group, Priority: pri}
}

// hid is a binding that dispatches but is never advertised: temporary aliases,
// teach-only keys and "explain why this is blocked" fallbacks.
func hid(h func() tea.Cmd, enabled func() bool, keys ...string) binding.Binding {
	return binding.Binding{Key: key.NewBinding(key.WithKeys(keys...)), Handler: h, Enabled: enabled}
}

func flashCmd(text string, sev component.Severity) tea.Cmd {
	return func() tea.Msg { return tui.FlashMsg{Text: text, Severity: sev} }
}

// teach is the migration flash for a key whose action moved. It never acts.
func teach(text string) func() tea.Cmd {
	return func() tea.Cmd { return flashCmd(text, component.Warn) }
}

func popCmd() tea.Cmd { return func() tea.Msg { return tui.PopScreenMsg{} } }

func keyRune(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func profileOf(s *session.Session) string {
	if s == nil {
		return ""
	}
	return s.Profile()
}

// cliLine is the CLI equivalent of v. ok is false when the view has none,
// which hides Y rather than offering a command that would not match the view.
func cliLine(v CLIView) (string, bool) {
	line, err := CLIEquivalentString(v)
	return line, err == nil
}

func copyCLI(line string) tea.Cmd {
	flash := CopyToClipboard(line).Flash("Copied: " + line)
	return func() tea.Msg { return flash }
}

// aliasFlash appends the migration note to a copy flash so one toast carries both.
func aliasFlash(f tui.FlashMsg, note string) tea.Cmd {
	f.Text += "  (" + note + ")"
	return func() tea.Msg { return f }
}

// hints renders the advertised bindings as "key:action", most important first.
// It is the legacy HelpKeys string, derived from Bindings so there is one source.
func hints(bs []binding.Binding) string {
	var out []string
	for _, k := range tui.BindingMap(bs).ShortHelp() {
		if h := k.Help(); h.Key != "" && h.Desc != "" {
			out = append(out, h.Key+":"+h.Desc)
		}
	}
	return strings.Join(out, "  ")
}

// safe makes tenant- or server-supplied text (names, values, error messages,
// captured output) safe to print: no terminal control sequences, bidi overrides
// or line breaks. Apply it to each field before composing or styling.
func safe(s string) string { return component.SanitizeTerminalText(s) }
