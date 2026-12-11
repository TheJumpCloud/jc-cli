package component

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// FilterChangedMsg is emitted when the committed filters change (Enter, or
// Backspace removing a chip). Typing alone never emits it.
type FilterChangedMsg struct {
	Filters    []filter.Expression
	SearchTerm string
}

// QueryKind classifies what the user typed into the filter prompt.
type QueryKind uint8

const (
	QueryEmpty QueryKind = iota
	QuerySearch
	QueryFilter
	QueryMalformed
)

// QueryInput is the parsed meaning of the prompt text.
type QueryInput struct {
	Kind   QueryKind
	Search string
	Filter filter.Expression
	Err    string // QueryMalformed only: one actionable sentence
}

var (
	identRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]*$`)
	opNameRe = regexp.MustCompile(`^[A-Za-z]+$`)
	validOps = map[string]bool{"eq": true, "ne": true, "gt": true, "gte": true, "lt": true, "lte": true}
	wrongOps = map[string]bool{"like": true, "contains": true, "in": true, "nin": true, "regex": true, "not": true, "neq": true,
		"equals": true, "startswith": true, "endswith": true, "match": true, "has": true}
	// opChars is the order internal/filter matches symbolic operators in.
	opChars = []string{"!=", ">=", "<=", ">", "<", "="}
)

// ParseQueryInput classifies raw prompt text.
//
//	~term            search for term
//	field=value      also !=  >=  <=  >  <   (internal/filter symbolic form)
//	field:value      equality shorthand
//	field:op:value   op is eq ne gt gte lt lte
//	anything else    bare text: a search
//
// fields, when non-empty, are the schema's field names: a filter on another
// field is malformed (a typo should not silently match nothing). The result
// is a pure function of raw so a live preview and Enter agree.
func ParseQueryInput(raw string, fields []string) QueryInput {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return QueryInput{}
	case strings.HasPrefix(raw, "~"):
		term := strings.TrimSpace(raw[1:])
		if term == "" {
			return QueryInput{Kind: QueryMalformed, Err: "~ needs a search term, e.g. ~alice"}
		}
		return QueryInput{Kind: QuerySearch, Search: term}
	}
	colon := strings.Index(raw, ":")
	op := -1
	for _, o := range opChars {
		if i := strings.Index(raw, o); i >= 0 && (op < 0 || i < op) {
			op = i
		}
	}
	var expr filter.Expression
	switch {
	case colon > 0 && (op < 0 || colon < op) && identRe.MatchString(raw[:colon]):
		field, rest := raw[:colon], raw[colon+1:]
		expr = filter.Expression{Field: field, Operator: "eq", Value: strings.TrimSpace(rest)}
		if mid, val, ok := strings.Cut(rest, ":"); ok && opNameRe.MatchString(mid) {
			switch {
			case validOps[mid]:
				expr = filter.Expression{Field: field, Operator: mid, Value: strings.TrimSpace(val)}
			case wrongOps[mid]: // a near miss; any other word is part of the value ("url:http://x")
				return QueryInput{Kind: QueryMalformed, Err: fmt.Sprintf("unknown operator %q: use eq, ne, gt, gte, lt or lte", mid)}
			}
		}
	case op > 0:
		e, err := filter.Parse(raw)
		if err != nil {
			return QueryInput{Kind: QueryMalformed, Err: err.Error()}
		}
		if !identRe.MatchString(e.Field) {
			return QueryInput{Kind: QueryMalformed, Err: fmt.Sprintf("%q is not a field name; use ~text to search for it", e.Field)}
		}
		expr = e
	case op == 0:
		return QueryInput{Kind: QueryMalformed, Err: fmt.Sprintf("missing field name before %q", raw)}
	default:
		return QueryInput{Kind: QuerySearch, Search: raw}
	}
	if expr.Value == "" {
		return QueryInput{Kind: QueryMalformed, Err: fmt.Sprintf("missing value for %s", expr.Field)}
	}
	if len(fields) > 0 {
		root, _, _ := strings.Cut(expr.Field, ".")
		known := false
		for _, f := range fields {
			known = known || f == expr.Field || f == root
		}
		if !known {
			return QueryInput{Kind: QueryMalformed, Err: fmt.Sprintf("unknown field %q (try %s)", expr.Field, strings.Join(nearest(expr.Field, fields, 4), ", "))}
		}
	}
	return QueryInput{Kind: QueryFilter, Filter: expr}
}

// nearest returns up to n fields, those sharing a prefix with word first.
func nearest(word string, fields []string, n int) []string {
	w := strings.ToLower(word)
	out := append([]string(nil), fields...)
	sort.SliceStable(out, func(i, j int) bool {
		pi := strings.HasPrefix(strings.ToLower(out[i]), w[:min(len(w), 2)])
		pj := strings.HasPrefix(strings.ToLower(out[j]), w[:min(len(w), 2)])
		return pi && !pj
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

type chip struct {
	search bool
	text   string
	expr   filter.Expression
}

// FilterBar is the list's query prompt: committed chips plus one text input.
// Typing only edits the input; Enter commits a chip; an empty Backspace removes
// the last chip. Fields (optional) enables Tab completion and field checking.
type FilterBar struct {
	input   textinput.Model
	chips   []chip
	focused bool
	err     string
	tabs    []string // completion cycle for the word being completed
	tabNext int
	Fields  []string
	Width   int
}

// NewFilterBar creates a new filter bar component.
func NewFilterBar() FilterBar {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "text, field=value or ~search"
	ti.CharLimit = 256
	return FilterBar{input: ti}
}

// Focused returns whether the filter bar has focus.
func (f *FilterBar) Focused() bool { return f.focused }

// Focus gives the filter bar input focus.
func (f *FilterBar) Focus() {
	f.focused = true
	f.input.Focus()
}

// Blur removes focus from the filter bar.
func (f *FilterBar) Blur() {
	f.focused = false
	f.input.Blur()
}

// Value is the uncommitted prompt text.
func (f *FilterBar) Value() string { return f.input.Value() }

// Err is the inline problem with the last Enter, if any.
func (f *FilterBar) Err() string { return f.err }

// Filters returns the committed filters.
func (f *FilterBar) Filters() []filter.Expression {
	var out []filter.Expression
	for _, c := range f.chips {
		if !c.search {
			out = append(out, c.expr)
		}
	}
	return out
}

// SearchTerm returns the committed search term.
func (f *FilterBar) SearchTerm() string {
	for _, c := range f.chips {
		if c.search {
			return c.text
		}
	}
	return ""
}

// HasChips reports whether anything is committed.
func (f *FilterBar) HasChips() bool { return len(f.chips) > 0 }

// ClearFilters removes all committed chips and the prompt text.
func (f *FilterBar) ClearFilters() {
	f.chips, f.err, f.tabs = nil, "", nil
	f.input.SetValue("")
}

// SetQuery replaces the committed chips (restoring a pin or a destination).
func (f *FilterBar) SetQuery(search string, filters []filter.Expression) {
	f.chips = nil
	for _, e := range filters {
		f.chips = append(f.chips, chip{expr: e})
	}
	if s := strings.TrimSpace(search); s != "" {
		f.chips = append(f.chips, chip{search: true, text: s})
	}
	f.err = ""
}

// RemoveLastChip drops the most recently committed chip.
func (f *FilterBar) RemoveLastChip() bool {
	if len(f.chips) == 0 {
		return false
	}
	f.chips = f.chips[:len(f.chips)-1]
	return true
}

// Suggestions are the schema fields the current word could complete to.
func (f *FilterBar) Suggestions() []string {
	v := f.input.Value()
	if v == "" || strings.ContainsAny(v, "~=:<>! ") {
		return nil
	}
	var out []string
	for _, fld := range f.Fields {
		if strings.HasPrefix(strings.ToLower(fld), strings.ToLower(v)) {
			out = append(out, fld)
		}
	}
	return out
}

// CanComplete reports whether Tab would do something: a field matches the word,
// or a cycle through several matches is under way.
func (f *FilterBar) CanComplete() bool { return len(f.Suggestions()) > 0 || len(f.tabs) > 1 }

func (f *FilterBar) changed() tea.Cmd {
	filters, search := f.Filters(), f.SearchTerm()
	return func() tea.Msg { return FilterChangedMsg{Filters: filters, SearchTerm: search} }
}

// Update handles input events while focused.
func (f *FilterBar) Update(msg tea.Msg) (FilterBar, tea.Cmd) {
	if !f.focused {
		return *f, nil
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "enter":
			return f.applyInput()
		case "esc":
			f.Blur()
			return *f, nil
		case "tab":
			f.complete()
			return *f, nil
		case "backspace":
			if f.input.Value() == "" && f.RemoveLastChip() {
				f.err = ""
				return *f, f.changed()
			}
		}
	}
	before := f.input.Value()
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	if f.input.Value() != before {
		f.err, f.tabs = "", nil
	}
	return *f, cmd
}

// complete fills in a schema field name; repeated Tab cycles the matches.
func (f *FilterBar) complete() {
	if f.tabs == nil {
		f.tabs, f.tabNext = f.Suggestions(), 0
	}
	if len(f.tabs) == 0 {
		return
	}
	f.input.SetValue(f.tabs[f.tabNext%len(f.tabs)] + "=")
	f.input.CursorEnd()
	f.tabNext++
	// Keep the cycle alive: SetValue is not a user edit.
}

// applyInput commits the prompt text as a chip.
func (f *FilterBar) applyInput() (FilterBar, tea.Cmd) {
	q := ParseQueryInput(f.input.Value(), f.Fields)
	switch q.Kind {
	case QueryEmpty:
		return *f, nil
	case QueryMalformed:
		f.err = q.Err
		return *f, nil
	case QuerySearch:
		kept := f.chips[:0:0]
		for _, c := range f.chips {
			if !c.search { // one search term: a new one replaces the old
				kept = append(kept, c)
			}
		}
		f.chips = append(kept, chip{search: true, text: q.Search})
	default:
		f.chips = append(f.chips, chip{expr: q.Filter})
	}
	f.input.SetValue("")
	f.err, f.tabs = "", nil
	return *f, f.changed()
}

// ChipText lists the committed chips as short, sanitized strings.
func (f *FilterBar) ChipText() []string {
	out := make([]string, len(f.chips))
	for i, c := range f.chips {
		if c.search {
			out[i] = "~" + SanitizeTerminalText(c.text)
		} else {
			out[i] = SanitizeTerminalText(c.expr.Field + OperatorSymbol(c.expr.Operator) + c.expr.Value)
		}
	}
	return out
}

// OperatorSymbol is the display form of a filter operator.
func OperatorSymbol(op string) string {
	switch op {
	case "ne":
		return "!="
	case "gt":
		return ">"
	case "gte":
		return ">="
	case "lt":
		return "<"
	case "lte":
		return "<="
	}
	return "="
}

// ChipsView is one line of chips no wider than width cells ("" with none).
func (f *FilterBar) ChipsView(width int) string {
	if len(f.chips) == 0 || width <= 0 {
		return ""
	}
	chipStyle := style.FilterChip.Padding(0).MarginRight(0)
	var parts []string
	used := 0
	texts := f.ChipText()
	for i, t := range texts {
		c := "[" + t + "]"
		w := lipgloss.Width(c)
		more := len(texts) - i - 1
		reserve := 0
		if more > 0 {
			reserve = len(fmt.Sprintf(" +%d", more))
		}
		if used+w+reserve > width {
			rest := len(texts) - i
			if len(parts) == 0 { // nothing placed yet: cut this chip to fit
				parts = append(parts, chipStyle.Render(truncateToWidth(c, max(1, width-reserve))))
				rest--
			}
			if rest > 0 {
				parts = append(parts, style.DimRow.Render(fmt.Sprintf("+%d", rest)))
			}
			break
		}
		parts = append(parts, chipStyle.Render(c))
		used += w + 1
	}
	return strings.Join(parts, " ")
}

// Prompt is the one-line input ("/ " prefix) fitted to Width cells.
func (f *FilterBar) Prompt() string {
	w := f.Width - 2
	if w < 4 {
		w = 4
	}
	f.input.Width = w - 1
	return truncateToWidth("/ "+f.input.View(), f.Width)
}

// View renders chips, the prompt (when focused) and the inline error.
func (f *FilterBar) View() string {
	var lines []string
	if c := f.ChipsView(f.Width); c != "" {
		lines = append(lines, c)
	}
	if f.focused {
		lines = append(lines, f.Prompt())
		if f.err != "" {
			lines = append(lines, style.Error.Render(truncateToWidth(SanitizeTerminalText(f.err), f.Width)))
		}
	}
	return strings.Join(lines, "\n")
}
