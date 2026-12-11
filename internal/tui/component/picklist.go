package component

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// PickListEvent is an intent for the host; Item is meaningful for enter and action.
type PickListEvent[T any] struct {
	Kind, Name, Filter string
	Item               T
}

const (
	PickListEnter         = "enter"
	PickListActionEvent   = "action"
	PickListFilterChanged = "filter_changed"
)

// PickListAction is available only in browse mode and only when Enabled permits it.
type PickListAction[T any] struct {
	Name    string
	Key     key.Binding
	Enabled func(T) bool
}

// PickListOptions describes the data adapters. IDs must be stable and unique.
// Row returns a JSON object for Specs; without it items are marshaled directly.
// Render is an alternative single-column row renderer.
//
// There is one way to learn that a row was chosen: the PickListEnter event
// (Enter is bound once, so it fires once per press). There is no callback.
type PickListOptions[T any] struct {
	ID      func(T) string
	Search  func(T) string
	Section func(T) string
	Row     func(T) json.RawMessage
	Render  func(T) string
	Specs   []Column
	Noun    string
	Actions []PickListAction[T]
}

// PickList owns a Table and its selection, filter and viewport. Use Update OR
// dispatch Bindings, not both for the same key. Forward returned commands.
type PickList[T any] struct {
	Width, Height int
	Loading       bool
	Err           error
	Options       PickListOptions[T]
	table         Table
	input         textinput.Model
	items         []T
	visible       []int // table row -> item index, -1 for a section
	// want is the ID the user last chose. A filter can hide it; clearing the
	// filter brings the cursor back to it. Cleared of meaning once it is gone
	// from the items altogether.
	want string
}

func NewPickList[T any](opts PickListOptions[T]) *PickList[T] {
	p := &PickList[T]{Options: opts}
	p.input = textinput.New()
	p.rebuild()
	return p
}

// SetItems replaces the snapshot and restores selection by stable ID when possible.
func (p *PickList[T]) SetItems(items []T) {
	p.items = append([]T(nil), items...)
	p.rebuild()
}

// Select moves the cursor to the item with this ID and reports whether it now
// holds the selection. It is false, and nothing moves, when the ID is unknown
// or the current filter hides the item (clear the filter first).
func (p *PickList[T]) Select(id string) bool {
	if p.Options.ID == nil || id == "" {
		return false
	}
	for row, i := range p.visible {
		if i >= 0 && p.Options.ID(p.items[i]) == id {
			p.table.Cursor = row
			p.clamp(1)
			p.want = id
			return true
		}
	}
	return false
}
func (p *PickList[T]) selectedID() string {
	v, ok := p.Selected()
	if ok && p.Options.ID != nil {
		return p.Options.ID(v)
	}
	return ""
}
func (p *PickList[T]) Selected() (T, bool) {
	var zero T
	i := p.table.Cursor
	if i < 0 || i >= len(p.visible) || p.visible[i] < 0 {
		return zero, false
	}
	return p.items[p.visible[i]], true
}
func (p *PickList[T]) Filter() string  { return p.input.Value() }
func (p *PickList[T]) Filtering() bool { return p.input.Focused() }

func (p *PickList[T]) rebuild() {
	id, old := p.want, p.table.Cursor
	wantKnown := false
	p.visible = nil
	p.table.Rows = nil
	p.table.Specs = p.Options.Specs
	if p.Options.Render != nil || len(p.table.Specs) == 0 {
		p.table.Specs = []Column{{Key: "value", Title: p.Options.Noun, Flex: 1}}
	}
	query := strings.ToLower(p.input.Value())
	section := ""
	first := true
	selected := -1
	for i, item := range p.items {
		if id != "" && p.Options.ID != nil && p.Options.ID(item) == id {
			wantKnown = true
		}
		search := fmt.Sprint(item)
		if p.Options.Search != nil {
			search = p.Options.Search(item)
		}
		if !strings.Contains(strings.ToLower(search), query) {
			continue
		}
		if p.Options.Section != nil {
			s := p.Options.Section(item)
			if s != "" && (first || s != section) {
				b, _ := json.Marshal(map[string]string{p.table.Specs[0].Key: SanitizeTerminalText(s)})
				p.table.Rows = append(p.table.Rows, b)
				p.visible = append(p.visible, -1)
			}
			section = s
		}
		first = false
		var row json.RawMessage
		if p.Options.Render != nil {
			b, _ := json.Marshal(map[string]string{"value": p.Options.Render(item)})
			row = b
		} else if p.Options.Row != nil {
			row = p.Options.Row(item)
		} else if len(p.Options.Specs) == 0 {
			b, _ := json.Marshal(map[string]string{"value": fmt.Sprint(item)})
			row = b
		} else {
			row, _ = json.Marshal(item)
		}
		if wantKnown && p.Options.ID(item) == id {
			selected = len(p.visible)
		}
		p.visible = append(p.visible, i)
		p.table.Rows = append(p.table.Rows, row)
	}
	p.table.Revision++
	if selected >= 0 {
		p.table.Cursor = selected
	} else {
		p.table.Cursor = old
	}
	p.clamp(1)
	if !wantKnown {
		p.want = p.selectedID() // deleted: the row the cursor landed on is the new intent
	}
}
func (p *PickList[T]) clamp(dir int) {
	n := len(p.visible)
	if n == 0 {
		p.table.Cursor = 0
		p.table.Offset = 0
		return
	}
	p.table.Cursor = max(0, min(p.table.Cursor, n-1))
	for p.visible[p.table.Cursor] < 0 {
		next := p.table.Cursor + dir
		if next < 0 || next >= n {
			dir = -dir
			next = p.table.Cursor + dir
		}
		if next < 0 || next >= n {
			return
		}
		p.table.Cursor = next
	}
	p.table.MoveCursor(0)
}
func (p *PickList[T]) move(d int)        { p.table.Cursor += d; p.clamp(d); p.remember() }
func (p *PickList[T]) jump(row, dir int) { p.table.Cursor = row; p.clamp(dir); p.remember() }

// remember records an explicit cursor move as the user's choice.
func (p *PickList[T]) remember() {
	if id := p.selectedID(); id != "" {
		p.want = id
	}
}
func (p *PickList[T]) event(kind, name string, item T) tea.Cmd {
	e := PickListEvent[T]{Kind: kind, Name: name, Filter: p.Filter(), Item: item}
	return func() tea.Msg { return e }
}
func (p *PickList[T]) filterChanged(before string) tea.Cmd {
	if before == p.Filter() {
		return nil
	}
	p.rebuild()
	var zero T
	return p.event(PickListFilterChanged, "", zero)
}

// Bindings returns only currently active actions. F1 remains owned by the host.
func (p *PickList[T]) Bindings() []binding.Binding {
	makeBinding := func(keys []string, label string, f func() tea.Cmd) binding.Binding {
		return binding.Binding{Key: key.NewBinding(key.WithKeys(keys...), key.WithHelp(keys[0], label)), Handler: f, Group: "List"}
	}
	if p.Filtering() {
		return []binding.Binding{makeBinding([]string{"esc"}, "clear or close filter", func() tea.Cmd {
			before := p.Filter()
			if before != "" {
				p.input.SetValue("")
			} else {
				p.input.Blur()
			}
			return p.filterChanged(before)
		}), makeBinding([]string{"enter"}, "finish filtering", func() tea.Cmd { p.input.Blur(); return nil }),
			// Arrows only: j and k are text while the filter has focus.
			makeBinding([]string{"down"}, "next", func() tea.Cmd { p.move(1); return nil }),
			makeBinding([]string{"up"}, "previous", func() tea.Cmd { p.move(-1); return nil })}
	}
	var bs []binding.Binding
	if !p.Loading && p.Err == nil {
		if _, ok := p.Selected(); ok {
			bs = append(bs, makeBinding([]string{"j", "down"}, "next", func() tea.Cmd { p.move(1); return nil }), makeBinding([]string{"k", "up"}, "previous", func() tea.Cmd { p.move(-1); return nil }), makeBinding([]string{"g", "home"}, "first", func() tea.Cmd { p.jump(0, 1); return nil }), makeBinding([]string{"G", "end"}, "last", func() tea.Cmd { p.jump(len(p.visible)-1, -1); return nil }))
			if p.rowShown() { // Enter on a row the user cannot see would be a blind choice
				bs = append(bs, makeBinding([]string{"enter"}, "select", func() tea.Cmd {
					item, ok := p.Selected()
					if !ok || !p.rowShown() {
						return nil
					}
					return p.event(PickListEnter, "", item)
				}))
			}
			for _, a := range p.Options.Actions {
				a := a
				item, _ := p.Selected()
				if !p.rowShown() || !a.Key.Enabled() || (a.Enabled != nil && !a.Enabled(item)) {
					continue
				}
				bs = append(bs, binding.Binding{Key: a.Key, Group: "List", Handler: func() tea.Cmd {
					item, ok := p.Selected()
					if !ok || !p.rowShown() || !a.Key.Enabled() || (a.Enabled != nil && !a.Enabled(item)) {
						return nil
					}
					return p.event(PickListActionEvent, a.Name, item)
				}})
			}
		}
		bs = append(bs, makeBinding([]string{"/"}, "filter", func() tea.Cmd { return p.input.Focus() }))
		if p.Filter() != "" {
			bs = append(bs, makeBinding([]string{"esc"}, "clear filter", func() tea.Cmd { before := p.Filter(); p.input.SetValue(""); return p.filterChanged(before) }))
		}
	}
	return bs
}

// Update handles one key. Hosts using a binding dispatcher should instead pass
// text-mode non-binding keys to Update and dispatch matching bindings only once.
func (p *PickList[T]) Update(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok {
		for _, b := range p.Bindings() {
			if b.Active() && key.Matches(k, b.Key) {
				return b.Handler()
			}
		}
		if p.Filtering() {
			before := p.Filter()
			var cmd tea.Cmd
			p.input, cmd = p.input.Update(msg)
			return tea.Batch(cmd, p.filterChanged(before))
		}
	}
	return nil
}

// rowShown reports whether the focused row is on screen at the current size.
// A list that was never sized (0x0) is the host's business and counts as shown.
func (p *PickList[T]) rowShown() bool {
	if p.Width == 0 && p.Height == 0 {
		return true
	}
	if p.Loading || p.Err != nil || len(p.visible) == 0 || p.Width <= 0 {
		return false
	}
	_, body := p.split()
	return body >= 1
}

// split returns the filter-prompt lines (0 or 1) and the lines left for the body.
func (p *PickList[T]) split() (prompt, body int) {
	if p.Filtering() || p.Filter() != "" {
		prompt = 1
	}
	return prompt, max(p.Height-prompt, 0)
}

// focusedLine renders only the focused row, for bodies too short for the
// table's two header lines plus a row.
func (p *PickList[T]) focusedLine() string {
	if p.table.Cursor < 0 || p.table.Cursor >= len(p.table.Rows) {
		return ""
	}
	t := Table{Specs: p.table.Specs, Rows: p.table.Rows[p.table.Cursor : p.table.Cursor+1], Width: p.Width, Height: 1}
	lines := strings.Split(t.View(), "\n")
	return lines[len(lines)-1]
}

// RowAt maps local view coordinates to a selectable item; headings are not rows.
func (p *PickList[T]) RowAt(x, y int) (T, bool) {
	var zero T
	if p.Loading || p.Err != nil || len(p.visible) == 0 || p.Width <= 0 || p.Height <= 0 {
		return zero, false
	}
	prompt, body := p.split()
	y -= prompt
	if y < 0 || y >= body || x < 0 || x >= p.Width {
		return zero, false
	}
	if body < 3 { // only the focused row is drawn, on the first body line
		if y != 0 {
			return zero, false
		}
		return p.Selected()
	}
	i, ok := p.table.RowAt(x, y)
	if !ok || i >= len(p.visible) || p.visible[i] < 0 {
		return zero, false
	}
	return p.items[p.visible[i]], true
}

func (p *PickList[T]) View() string {
	if p.Width <= 0 || p.Height <= 0 {
		return ""
	}
	prompt, h := p.split()
	prefix := ""
	if prompt > 0 {
		prefix = cutWidth("/"+SanitizeTerminalText(p.Filter()), p.Width)
	}
	if h <= 0 {
		return prefix
	}
	var body string
	switch {
	case p.Loading:
		body = (Loading{Width: p.Width, Height: h, Noun: SanitizeTerminalText(p.Options.Noun)}).View()
	case p.Err != nil:
		body = (ErrorPanel{Width: p.Width, Height: h, Err: p.Err}).View()
	case len(p.visible) == 0:
		body = (Empty{Width: p.Width, Height: h, Noun: SanitizeTerminalText(p.Options.Noun), Filter: SanitizeTerminalText(p.Filter())}).View()
	default:
		p.table.Width = p.Width
		p.table.Height = max(h-2, 1)
		p.clamp(1)
		if h < 3 {
			body = p.focusedLine()
		} else {
			body = p.table.View()
		}
	}
	if prefix != "" || prompt > 0 {
		if body != "" {
			return prefix + "\n" + body
		}
		return prefix
	}
	return body
}
