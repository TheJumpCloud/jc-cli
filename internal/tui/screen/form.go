package screen

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// formField holds the state for a single editable field.
type formField struct {
	def         schema.FieldDef
	label       string
	input       textinput.Model
	boolVal     bool
	boolTouched bool     // tracks whether user explicitly toggled the bool
	original    string   // for edit change detection
	secret      bool     // masked on screen and redacted from every preview
	synthetic   bool     // added by the form, not in the schema (password pair)
	enum        []string // closed option list declared by the schema description
}

// FormScreen provides a create/edit form for a resource.
type FormScreen struct {
	entry      tui.ResourceEntry
	mode       string // "create" or "edit"
	editID     string // populated in edit mode
	editName   string
	fields     []formField
	complex    []string // schema fields the form cannot edit (arrays, objects)
	focusIdx   int
	problems   map[int]string // validation problems by field index
	fetcher    *fetch.Fetcher
	fetcherSet bool
	generation int64
	submitting bool
	err        string
	width      int
	height     int
	spinner    spinner.Model
	session    *session.Session

	confirm    *component.Confirm // the plan, or the discard question
	approved   *session.Action    // set by the plan's confirmation callback
	discarded  bool               // set by the discard confirmation callback
	discarding bool               // confirm is the discard question, not a plan
}

// SetSession attaches the session; its fetcher is used unless one was injected.
func (f *FormScreen) SetSession(s *session.Session) {
	f.session = s
	f.confirm, f.approved = nil, nil
	if s != nil && s.Fetcher() != nil && !f.fetcherSet {
		f.fetcher = s.Fetcher()
	}
}

// NewFormScreen creates a form screen.
// data is nil for create mode; for edit mode it contains the current resource JSON.
func NewFormScreen(entry tui.ResourceEntry, mode string, data json.RawMessage) *FormScreen {
	s := spinner.New()
	s.Spinner = style.Glyphs().Spinner
	s.Style = style.Spinner

	// Parse existing data for edit mode.
	var obj map[string]json.RawMessage
	if data != nil {
		_ = json.Unmarshal(data, &obj)
	}

	var editID, editName string
	if mode == "edit" && obj != nil {
		if raw, ok := obj[entry.Schema.IDField]; ok {
			var id string
			if json.Unmarshal(raw, &id) == nil {
				editID = id
			}
		}
		if raw, ok := obj[entry.Schema.NameField]; ok {
			editName = extractStringValue(raw)
		}
	}

	var fields []formField
	for _, fd := range entry.Schema.Fields {
		// Skip the ID field, server-generated fields and fields that cannot
		// change after create (the schema says so in the description).
		if fd.Name == entry.Schema.IDField || fd.ReadOnly {
			continue
		}
		if mode == "edit" && strings.Contains(fd.Description, "cannot be changed") {
			continue
		}
		// Complex types cannot be edited as simple text.
		if fd.Type == "array" || fd.Type == "object" || strings.HasSuffix(fd.Type, "[]") {
			continue
		}

		ff := formField{def: fd, label: humanLabel(fd.Name), enum: enumOptions(fd.Description), secret: secretField(fd)}
		ff.input = newFormInput(fd.Required)
		if ff.secret {
			ff.input.EchoMode = textinput.EchoPassword
		}

		// Pre-populate for edit mode.
		if obj != nil && !ff.secret {
			if raw, ok := obj[fd.Name]; ok && string(raw) != "null" {
				switch fd.Type {
				case "bool":
					var b bool
					if json.Unmarshal(raw, &b) == nil {
						ff.boolVal = b
						ff.original = strconv.FormatBool(b)
					}
				default:
					val := safe(extractStringValue(raw)) // tenant text: no control or bidi characters
					ff.input.SetValue(val)
					ff.original = val
				}
			}
		}
		fields = append(fields, ff)
	}
	// Required fields first; schema order within each group.
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].def.Required && !fields[j].def.Required })

	// Add password + confirmation fields for user create.
	if entry.Key == "users" && mode == "create" {
		for _, p := range []struct{ name, desc string }{
			{"password", "Initial password; leave blank to let the user set their own"},
			{"password_confirm", "Type the password again"},
		} {
			ff := formField{def: schema.FieldDef{Name: p.name, Type: "string", Description: p.desc}, label: humanLabel(p.name), secret: true, synthetic: true}
			ff.input = newFormInput(false)
			ff.input.EchoMode = textinput.EchoPassword
			fields = append(fields, ff)
		}
	}

	// Focus the first field.
	if len(fields) > 0 && fields[0].def.Type != "bool" {
		fields[0].input.Focus()
	}

	f := &FormScreen{
		entry:    entry,
		mode:     mode,
		editID:   editID,
		editName: editName,
		fields:   fields,
		complex:  skippedComplex(entry),
		problems: map[int]string{},
		fetcher:  fetch.NewFetcher(),
		spinner:  s,
	}
	f.updateFieldWidths()
	return f
}

func newFormInput(required bool) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "(optional)"
	if required {
		ti.Placeholder = "(required)"
	}
	ti.CharLimit = 256
	return ti
}

// extractStringValue converts a json.RawMessage to a display string.
func extractStringValue(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	// Try number.
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	// Try bool (for non-bool fields that happen to hold booleans).
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return strconv.FormatBool(b)
	}
	return strings.Trim(string(raw), `"`)
}

// TextInputActive reports whether the form has active text input,
// so the app skips single-key shortcuts (q, ?) that conflict with typing.
func (f *FormScreen) TextInputActive() bool {
	return !f.submitting
}

// Dirty reports an edited field, so a clean form can be left with ctrl+o or H.
func (f *FormScreen) Dirty() bool {
	for _, ff := range f.fields {
		if ff.def.Type == "bool" {
			if ff.boolVal != (ff.original == "true") {
				return true
			}
		} else if ff.input.Value() != ff.original {
			return true
		}
	}
	return false
}

// Busy is true while a save is in flight, so q cannot quit and drop the result.
func (f *FormScreen) Busy() bool { return f.submitting }

// Confirming reports the plan or discard prompt, which owns the next key.
func (f *FormScreen) Confirming() bool { return f.confirm != nil }

// HelpKeys is the legacy hint string, derived from Bindings.
func (f *FormScreen) HelpKeys() string { return hints(f.Bindings()) }

// SetFetcher allows injecting a custom fetcher (for tests).
func (f *FormScreen) SetFetcher(ft *fetch.Fetcher) {
	f.fetcher, f.fetcherSet = ft, true
}

// Title is "New user" or "Edit user jdoe".
func (f *FormScreen) Title() string {
	if f.mode == "edit" {
		t := "Edit " + formNoun(f.entry)
		if n := safe(f.editName); n != "" {
			t += " " + n
		}
		return t
	}
	return "New " + formNoun(f.entry)
}

func (f *FormScreen) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, f.spinner.Tick)
}

func (f *FormScreen) focused() *formField {
	if f.focusIdx < 0 || f.focusIdx >= len(f.fields) {
		return nil
	}
	return &f.fields[f.focusIdx]
}

func (f *FormScreen) boolFocused() bool {
	ff := f.focused()
	return ff != nil && ff.def.Type == "bool"
}

// Bindings are the keys of the current mode; footer, help and dispatch share them.
// j and k are never bound: they are text.
func (f *FormScreen) Bindings() []binding.Binding {
	switch {
	case f.submitting:
		return []binding.Binding{hid(teach("Saving, wait for it to finish"), nil, "esc")}
	case f.confirm != nil:
		cancel := func() tea.Cmd { return f.confirmKey(tea.KeyMsg{Type: tea.KeyEsc}) }
		if f.confirm.Phase() == component.PhaseTyping {
			// Printable keys are the typed phrase; only esc is a binding.
			return []binding.Binding{adv(groupAct, 90, "esc", "cancel", []string{"esc"}, cancel, nil)}
		}
		// Lowercase only: Y means "copy CLI" elsewhere and must never confirm a write.
		return []binding.Binding{
			adv(groupAct, 100, "y", "confirm", []string{"y"}, func() tea.Cmd { return f.confirmKey(keyRune('y')) }, nil),
			adv(groupAct, 90, "n/esc", "cancel", []string{"n", "esc"}, cancel, nil),
		}
	}
	verb := f.verb()
	writeOK := func() bool { return registryWriteAvailable(f.session, f.entry, verb) }
	last := func() bool { return len(f.fields) == 0 || f.focusIdx == len(f.fields)-1 }
	hasFields := func() bool { return len(f.fields) > 1 }
	enterDesc := "next"
	if last() {
		enterDesc = "save"
	}
	return []binding.Binding{
		adv(groupAct, 100, "ctrl+s", "save", []string{"ctrl+s"}, f.submit, writeOK),
		hid(func() tea.Cmd { return writeBlockedFlash(f.session, "no authorizable CLI path for "+verb) }, func() bool { return !writeOK() }, "ctrl+s"),
		adv(groupNav, 90, "tab", "next", []string{"tab", "down"}, func() tea.Cmd { f.moveFocus(1); return nil }, hasFields),
		adv(groupNav, 80, "shift+tab", "prev", []string{"shift+tab", "up"}, func() tea.Cmd { f.moveFocus(-1); return nil }, hasFields),
		adv(groupAct, 85, "space", "toggle", []string{" ", "left", "right"}, f.toggleBool, f.boolFocused),
		adv(groupNav, 70, "enter", enterDesc, []string{"enter"}, f.enter, nil),
		adv(groupNav, 50, "esc", "cancel", []string{"esc"}, f.leave, nil),
		hid(f.leave, nil, "ctrl+o"),
	}
}

func (f *FormScreen) toggleBool() tea.Cmd {
	if ff := f.focused(); ff != nil && ff.def.Type == "bool" {
		ff.boolVal = !ff.boolVal
		ff.boolTouched = true
	}
	return nil
}

// enter moves to the next field, and saves from the last one.
func (f *FormScreen) enter() tea.Cmd {
	if len(f.fields) == 0 || f.focusIdx == len(f.fields)-1 {
		return f.submit()
	}
	f.moveFocus(1)
	return nil
}

// leave goes back, asking first when there are unsaved changes.
func (f *FormScreen) leave() tea.Cmd {
	if !f.Dirty() {
		return popCmd()
	}
	f.confirm = component.NewSimpleConfirm("Discard changes?", func() { f.discarded = true })
	f.discarding = true
	f.sizeConfirm()
	return nil
}

func (f *FormScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		f.height = msg.Height
		f.updateFieldWidths()
		f.sizeConfirm()
		return f, nil

	case fetch.MutationResultMsg:
		if msg.Generation != f.generation {
			return f, nil
		}
		f.submitting = false
		if msg.Err != nil {
			f.err = safe(msg.Err.Error())
			return f, nil
		}
		action := "Created"
		if f.mode == "edit" {
			action = "Updated"
		}
		text := action + " " + formNoun(f.entry)
		if n := safe(f.savedName(msg.Data)); n != "" {
			text += " " + n
		}
		return f, tea.Batch(
			func() tea.Msg { return tui.FlashMsg{Text: text} },
			func() tea.Msg { return tui.PopScreenMsg{} },
			func() tea.Msg { return tui.RefreshListMsg{} },
		)

	case spinner.TickMsg:
		if f.submitting {
			var cmd tea.Cmd
			f.spinner, cmd = f.spinner.Update(msg)
			return f, cmd
		}
		return f, nil

	case tea.KeyMsg:
		if f.submitting {
			return f, nil
		}
		if f.confirm != nil {
			return f, f.confirmKey(msg)
		}
		if cmd, ok := tui.BindingMap(f.Bindings()).Dispatch(msg); ok {
			return f, cmd
		}
		if ff := f.focused(); ff != nil && ff.def.Type != "bool" {
			var cmd tea.Cmd
			ff.input, cmd = ff.input.Update(msg)
			return f, cmd
		}
	}

	return f, nil
}

// focusField moves focus without validating the field being left.
func (f *FormScreen) focusField(i int) {
	if len(f.fields) == 0 {
		return
	}
	f.fields[f.focusIdx].input.Blur()
	f.focusIdx = i
	if f.fields[i].def.Type != "bool" {
		f.fields[i].input.Focus()
	}
}

// moveFocus moves the field focus by delta (wrapping), revalidating the field left.
func (f *FormScreen) moveFocus(delta int) {
	n := len(f.fields)
	if n == 0 {
		return
	}
	f.revalidate(f.focusIdx)
	f.focusField(((f.focusIdx+delta)%n + n) % n)
}

func (f *FormScreen) View() string {
	title := style.Subtitle.Render(f.cell(f.Title()))
	if f.confirm != nil {
		return title + "\n" + f.confirm.View()
	}
	if f.submitting {
		return title + "\n" + f.spinner.View() + " Saving..."
	}

	// Fixed chrome around the scrolling field list. It shrinks, never the
	// focused field: summary list, then complex-field note, then server error.
	var desc string
	if ff := f.focused(); ff != nil {
		d := safe(ff.def.Description)
		if ff.def.Type == "int" {
			d += " (whole number)"
		}
		desc = style.Help.Render(f.cell("  " + d))
	}
	apiErr := f.wrapped("Error: "+safe(f.err), 3)
	if f.err == "" {
		apiErr = nil
	}
	note := f.complexNote()
	listAll := true
	for level := 0; ; level++ {
		var tail []string
		if note != "" && level < 2 {
			tail = append(tail, style.Help.Render(f.cell(note)))
		}
		if desc != "" {
			tail = append(tail, desc)
		}
		var errs []string
		for _, l := range f.problemSummary(listAll) {
			errs = append(errs, style.Error.Render(f.cell(l)))
		}
		errs = append(errs, apiErr...)
		lines, focusLine := f.fieldLines()
		budget := f.height - 1 - len(errs) - len(tail)
		if f.height > 0 && budget < 4 && level < 3 {
			listAll = level < 0
			if level == 1 && len(apiErr) > 1 {
				apiErr = apiErr[:1]
			}
			continue
		}
		if f.height > 0 {
			budget = max(1, budget)
		} else {
			budget = 0
		}
		out := append([]string{title}, errs...)
		out = append(out, windowLines(lines, focusLine, budget)...)
		return strings.Join(append(out, tail...), "\n")
	}
}

// wrapped word-wraps s to the form width in at most n lines, styled as an error.
func (f *FormScreen) wrapped(s string, n int) []string {
	w := f.width
	if w <= 0 {
		w = 80
	}
	parts := strings.Split(ansi.Wordwrap(s, w, ""), "\n")
	if len(parts) > n {
		parts = parts[:n]
		parts[n-1] = ansi.Truncate(parts[n-1], max(1, w-1), "") + "..."
	}
	for i := range parts {
		parts[i] = style.Error.Render(ansi.Truncate(parts[i], w, ""))
	}
	return parts
}

// hasVerb checks whether a verb slice contains a specific verb.
func hasVerb(verbs []string, verb string) bool {
	for _, v := range verbs {
		if v == verb {
			return true
		}
	}
	return false
}
