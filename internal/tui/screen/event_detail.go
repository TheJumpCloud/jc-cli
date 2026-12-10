package screen

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/ask"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/viper"
)

// ansiEscapeRe matches ANSI CSI and OSC escape sequences.
var ansiEscapeRe = regexp.MustCompile(`\x1b(?:\[[0-9;]*[a-zA-Z]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)

// sanitizeTerminalText strips ANSI escape sequences and control characters
// from untrusted text to prevent terminal injection.
func sanitizeTerminalText(s string) string {
	s = ansiEscapeRe.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1 // drop
		}
		return r
	}, s)
}

// newAskClientFunc creates an ask.Client from config. Overridable in tests.
var newAskClientFunc = func() (ask.Client, error) {
	provider := ask.Provider(viper.GetString("ask.provider"))
	apiKey := resolveAskAPIKey()
	model := viper.GetString("ask.model")
	url := viper.GetString("ask.url")
	return ask.NewClient(provider, apiKey, model, url)
}

// resolveAskAPIKey returns the LLM API key from env or config.
func resolveAskAPIKey() string {
	if key := os.Getenv("JC_ASK_API_KEY"); key != "" {
		return key
	}
	return viper.GetString("ask.api_key")
}

// ExplainResultMsg carries the AI explanation result back to the screen.
type ExplainResultMsg struct {
	Explanation string
	Generation  int64
	Err         error
}

// EventDetailScreen shows all fields of a single insights event.
type EventDetailScreen struct {
	data     json.RawMessage
	viewport viewport.Model
	spinner  spinner.Model
	ready    bool
	width    int
	height   int

	exporting bool

	// AI explanation state.
	explaining  bool
	explanation string
	explainErr  string
	explainGen  int64
}

// NewEventDetailScreen creates an event detail screen from raw event JSON.
func NewEventDetailScreen(data json.RawMessage) *EventDetailScreen {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = style.Spinner

	return &EventDetailScreen{
		data:    data,
		spinner: s,
	}
}

func (e *EventDetailScreen) Title() string {
	return component.ExtractName(e.data, "event_type")
}

func (e *EventDetailScreen) Init() tea.Cmd { return nil }

func (e *EventDetailScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		e.width = msg.Width
		e.height = msg.Height
		headerHeight := 3
		if !e.ready {
			e.viewport = viewport.New(msg.Width, msg.Height-headerHeight-2)
			e.ready = true
		} else {
			e.viewport.Width = msg.Width
			e.viewport.Height = msg.Height - headerHeight - 2
		}
		e.viewport.SetContent(e.renderContent())
		return e, nil

	case ExplainResultMsg:
		if msg.Generation != e.explainGen {
			return e, nil
		}
		e.explaining = false
		if msg.Err != nil {
			e.explainErr = msg.Err.Error()
		} else {
			e.explanation = sanitizeTerminalText(msg.Explanation)
		}
		if e.ready {
			e.viewport.SetContent(e.renderContent())
			e.viewport.GotoBottom()
		}
		return e, nil

	case spinner.TickMsg:
		if e.explaining {
			var cmd tea.Cmd
			e.spinner, cmd = e.spinner.Update(msg)
			// Re-render viewport to animate the spinner.
			if e.ready {
				e.viewport.SetContent(e.renderContent())
				e.viewport.GotoBottom()
			}
			return e, cmd
		}
		return e, nil

	case tea.KeyMsg:
		if cmd, ok := tui.BindingMap(e.Bindings()).Dispatch(msg); ok {
			return e, cmd
		}
		if e.exporting {
			e.exporting = false // any other key cancels the format prompt
			return e, nil
		}
		var cmd tea.Cmd
		e.viewport, cmd = e.viewport.Update(msg)
		return e, cmd
	}

	return e, nil
}

// copyJSON copies the event as indented JSON.
func (e *EventDetailScreen) copyJSON() tui.FlashMsg {
	raw, err := json.MarshalIndent(json.RawMessage(e.data), "", "  ")
	if err != nil {
		return tui.FlashMsg{Text: "Copy error: " + err.Error(), Severity: component.Error}
	}
	return CopyToClipboard(string(raw)).Flash("Copied event JSON")
}

// Busy lights the header activity indicator while the explanation is running.
func (e *EventDetailScreen) Busy() bool { return e.explaining }

// SafeToLeave: the explanation only reads; leaving drops its result.
func (e *EventDetailScreen) SafeToLeave() bool { return true }

// Confirming reports the export format prompt, which owns the next key.
func (e *EventDetailScreen) Confirming() bool { return e.exporting }

// Bindings: y copies JSON on events (not an ID), and x stays Explain.
func (e *EventDetailScreen) Bindings() []binding.Binding {
	if e.exporting {
		exp := func(r rune) func() tea.Cmd { return func() tea.Cmd { return e.handleExportKey(keyRune(r)) } }
		return []binding.Binding{
			adv(groupAct, 90, "j", "json clipboard", []string{"j"}, exp('j'), nil),
			adv(groupAct, 80, "J", "json file", []string{"J"}, exp('J'), nil),
			adv(groupAct, 70, "esc", "cancel", []string{"esc"}, func() tea.Cmd { e.exporting = false; return nil }, nil),
		}
	}
	return []binding.Binding{
		hid(popCmd, nil, "esc"),
		adv(groupAct, 70, "x", "explain", []string{"x"}, e.triggerExplain, func() bool { return !e.explaining }),
		adv(groupAct, 60, "y", "copy JSON", []string{"y"}, func() tea.Cmd { f := e.copyJSON(); return func() tea.Msg { return f } }, nil),
		hid(func() tea.Cmd { return aliasFlash(e.copyJSON(), "Copy JSON moved to y") }, nil, "c"),
		adv(groupAct, 8, "ctrl+e", "export", []string{"ctrl+e"}, func() tea.Cmd { e.exporting = true; return nil }, nil),
		hid(teach("Export moved to ctrl+e"), nil, "e"),
	}
}

func (e *EventDetailScreen) triggerExplain() tea.Cmd {
	e.explaining = true
	e.explanation = ""
	e.explainErr = ""
	e.explainGen++
	gen := e.explainGen

	if e.ready {
		e.viewport.SetContent(e.renderContent())
		e.viewport.GotoBottom()
	}

	return tea.Batch(e.spinner.Tick, func() tea.Msg {
		client, err := newAskClientFunc()
		if err != nil {
			return ExplainResultMsg{Generation: gen, Err: err}
		}

		prompt := fmt.Sprintf(
			"Explain this JumpCloud security event in plain English. "+
				"What happened, who did it, and is it concerning? "+
				"Use plain text only, no markdown formatting, no headers, no bullets. "+
				"Keep the explanation concise (2-4 sentences).\n\nEvent:\n%s",
			string(e.data),
		)

		result, err := client.Translate(prompt, 1)
		if err != nil {
			return ExplainResultMsg{Generation: gen, Err: err}
		}

		// Translate() splits LLM output into Commands (first lines) and
		// Explanation (text after a blank line). Since we're asking for an
		// explanation rather than CLI commands, the response may land in
		// either field. Combine both to capture the full text.
		var parts []string
		if len(result.Commands) > 0 {
			parts = append(parts, strings.Join(result.Commands, " "))
		}
		if result.Explanation != "" {
			parts = append(parts, result.Explanation)
		}

		return ExplainResultMsg{
			Generation:  gen,
			Explanation: strings.Join(parts, "\n\n"),
		}
	})
}

func (e *EventDetailScreen) handleExportKey(msg tea.KeyMsg) tea.Cmd {
	e.exporting = false
	switch msg.String() {
	case "j":
		flash, err := exportSingleToClipboard(e.data)
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	case "J":
		flash, err := exportSingleToFile(e.data, "event", "json")
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	}
	return nil
}

func (e *EventDetailScreen) renderContent() string {
	var sb strings.Builder

	// Render key-value fields.
	sb.WriteString(e.renderFields())

	// Use available width for wrapping; fall back to 80 if not yet known.
	wrapWidth := e.width
	if wrapWidth <= 0 {
		wrapWidth = 80
	}

	// Render AI explanation section.
	if e.explaining {
		sb.WriteString("\n")
		sb.WriteString(style.SectionHeader.Render("AI Explanation"))
		sb.WriteString("\n")
		sb.WriteString(e.spinner.View())
		sb.WriteString(" Analyzing event...")
		sb.WriteString("\n")
	} else if e.explainErr != "" {
		sb.WriteString("\n")
		sb.WriteString(style.SectionHeader.Render("AI Explanation"))
		sb.WriteString("\n")
		sb.WriteString(style.Error.Width(wrapWidth).Render("Error: " + e.explainErr))
		sb.WriteString("\n")
	} else if e.explanation != "" {
		sb.WriteString("\n")
		sb.WriteString(style.SectionHeader.Render("AI Explanation"))
		sb.WriteString("\n")
		sb.WriteString(style.FieldValue.Width(wrapWidth).Render(e.explanation))
		sb.WriteString("\n")
	}

	return sb.String()
}

func (e *EventDetailScreen) renderFields() string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(e.data, &obj); err != nil {
		return style.Error.Render("Failed to parse event data")
	}

	var fieldNames []string
	for k := range obj {
		fieldNames = append(fieldNames, k)
	}
	sort.Strings(fieldNames)

	var sb strings.Builder
	maxKeyLen := 0
	for _, k := range fieldNames {
		if len(k) > maxKeyLen {
			maxKeyLen = len(k)
		}
	}

	for _, k := range fieldNames {
		v := obj[k]
		keyStr := style.FieldKey.Render(fmt.Sprintf("%-*s", maxKeyLen, k))
		val := formatDetailValue(v)
		sb.WriteString(keyStr + "  " + style.FieldValue.Render(val) + "\n")
	}

	return sb.String()
}

func (e *EventDetailScreen) View() string {
	var sb strings.Builder

	// Title header.
	eventType := component.ExtractName(e.data, "event_type")
	timestamp := component.ExtractName(e.data, "timestamp")
	title := "Event Detail"
	if eventType != "" {
		title = eventType
	}
	if timestamp != "" {
		title += " / " + timestamp
	}
	sb.WriteString(style.Subtitle.Render(title))
	sb.WriteString("\n\n")

	if e.ready {
		sb.WriteString(e.viewport.View())
	} else {
		sb.WriteString(e.renderContent())
	}

	sb.WriteString("\n")
	if e.exporting {
		sb.WriteString(style.Help.Render("Export: [j]son clipboard  [J]son file  [esc] cancel"))
		sb.WriteString("\n")
	}

	return sb.String()
}
