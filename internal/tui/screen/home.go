package screen

import (
	"fmt"
	"sort"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// gridCursor tracks position in the grid: a column, and a row among that
// column's selectable cells (entries, and category headers while collapsed).
type gridCursor struct {
	col int
	row int
}

// gridCell is one row of a column: a category header or a registry entry.
type gridCell struct {
	cat    tui.Category
	header bool
	count  int // entries under a header
	entry  *tui.ResourceEntry
}

// minGridCols is the narrowest width that gets two columns; wideGridCols gets three.
const (
	minGridCols  = 80
	wideGridCols = 120
	maxColWidth  = 48
)

// HomeScreen shows a categorized grid of registry entries, a Pinned row above
// it, and the description of whatever is focused below.
type HomeScreen struct {
	entries   []tui.ResourceEntry
	resolver  *DestinationResolver
	filtered  []tui.ResourceEntry
	cursor    int // filter mode: index into filtered
	gridCur   gridCursor
	filter    textinput.Model
	filtering bool
	width     int
	height    int
	sized     bool
	columns   int
	collapsed map[tui.Category]bool

	session *session.Session
	pins    []config.Pin // visible to the session, in stored order
	pinCur  int
	onPins  bool   // focus is in the Pinned row
	notice  string // pending flash: unreadable pins or legacy bookmarks
	noticeE bool
	warned  bool // the legacy-bookmark notice is shown once
}

// NewHomeScreen creates the home screen with all registry entries.
func NewHomeScreen(entries []tui.ResourceEntry) *HomeScreen {
	ti := textinput.New()
	ti.Placeholder = "Type to filter..."
	ti.CharLimit = 64

	h := &HomeScreen{
		entries:   entries,
		resolver:  NewDestinationResolver(entries),
		filter:    ti,
		columns:   1, // until the first WindowSizeMsg
		collapsed: map[tui.Category]bool{},
	}
	h.filtered = sortedByCategory(entries)
	h.loadPins()
	return h
}

func (h *HomeScreen) Title() string { return "Home" }

// SetSession attaches the session; pins are scoped to its profile, org and region.
func (h *HomeScreen) SetSession(s *session.Session) {
	h.session = s
	h.loadPins()
}

// TextInputActive reports whether the home screen has active text input.
func (h *HomeScreen) TextInputActive() bool { return h.filtering }

// Init shows a one-time notice about pins that could not be read, or legacy
// bookmarks that could not be migrated.
func (h *HomeScreen) Init() tea.Cmd {
	if !h.warned {
		h.warned = true
		if t := legacyNotice(); t != "" && h.notice == "" {
			h.notice = t
		}
	}
	return h.takeNotice()
}

func (h *HomeScreen) takeNotice() tea.Cmd {
	if h.notice == "" {
		return nil
	}
	sev := component.Info
	if h.noticeE {
		sev = component.Error
	}
	text := h.notice
	h.notice = ""
	return flashCmd(text, sev)
}

// Reveal re-reads the pins: a list or detail above may have added one.
func (h *HomeScreen) Reveal() tea.Cmd {
	h.loadPins()
	return h.takeNotice()
}

// sortedByCategory copies entries ordered by category (CategoryOrder first),
// keeping each category's own order.
func sortedByCategory(entries []tui.ResourceEntry) []tui.ResourceEntry {
	out := append([]tui.ResourceEntry(nil), entries...)
	rank := map[tui.Category]int{}
	for i, c := range tui.CategoryOrder {
		rank[c] = i
	}
	r := func(c tui.Category) int {
		if v, ok := rank[c]; ok {
			return v
		}
		return len(rank)
	}
	sort.SliceStable(out, func(i, j int) bool { return r(out[i].Category) < r(out[j].Category) })
	return out
}

// categories lists the categories present in entries, in display order.
func categories(entries []tui.ResourceEntry) []tui.Category {
	present := map[tui.Category]bool{}
	for _, e := range entries {
		present[e.Category] = true
	}
	var out []tui.Category
	for _, c := range tui.CategoryOrder {
		if present[c] {
			out = append(out, c)
			delete(present, c)
		}
	}
	for _, e := range entries {
		if present[e.Category] { // unknown categories follow, so no entry is unreachable
			out = append(out, e.Category)
			delete(present, e.Category)
		}
	}
	return out
}

func categoryTitle(c tui.Category) string {
	if c == "" {
		return "Other"
	}
	return safe(string(c))
}

// updateColumns sets the column count from the width: two from 80, three when wide.
func (h *HomeScreen) updateColumns() {
	switch {
	case h.width >= wideGridCols:
		h.columns = 3
	case h.width >= minGridCols:
		h.columns = 2
	default:
		h.columns = 1
	}
}

// buildColumns splits the categories, in display order, into h.columns
// contiguous runs of about equal height. A collapsed category is one row.
func (h *HomeScreen) buildColumns() [][]gridCell {
	byCat := map[tui.Category][]*tui.ResourceEntry{}
	for i := range h.filtered {
		e := &h.filtered[i]
		byCat[e.Category] = append(byCat[e.Category], e)
	}
	cats := categories(h.filtered)
	weight := func(c tui.Category) int {
		if h.collapsed[c] {
			return 2
		}
		return len(byCat[c]) + 2 // header and the blank line between categories
	}
	total := 0
	for _, c := range cats {
		total += weight(c)
	}
	target := (total + h.columns - 1) / h.columns

	cols := make([][]gridCell, h.columns)
	col, used := 0, 0
	for _, c := range cats {
		w := weight(c)
		// Start the next column when adding c overshoots the target by more than
		// stopping short of it, so the split stays close to even.
		if used > 0 && col < h.columns-1 && used+w-target > target-used {
			col, used = col+1, 0
		}
		if used > 0 {
			cols[col] = append(cols[col], gridCell{}) // spacer
		}
		cols[col] = append(cols[col], gridCell{cat: c, header: true, count: len(byCat[c])})
		if !h.collapsed[c] {
			for _, e := range byCat[c] {
				cols[col] = append(cols[col], gridCell{cat: c, entry: e})
			}
		}
		used += w
	}
	return cols
}

func (c gridCell) spacer() bool { return !c.header && c.entry == nil }

// selectable is every cell the cursor can rest on: entries, and the header of
// a collapsed category (the only way back in).
func (h *HomeScreen) selectable(col []gridCell) []gridCell {
	var out []gridCell
	for _, c := range col {
		if c.entry != nil || (c.header && h.collapsed[c.cat]) {
			out = append(out, c)
		}
	}
	return out
}

// focusedCell is the grid cell under the cursor, when the grid has focus.
func (h *HomeScreen) focusedCell() (gridCell, bool) {
	if h.onPins || h.filtering {
		return gridCell{}, false
	}
	cols := h.buildColumns()
	if h.gridCur.col < 0 || h.gridCur.col >= len(cols) {
		return gridCell{}, false
	}
	items := h.selectable(cols[h.gridCur.col])
	if h.gridCur.row < 0 || h.gridCur.row >= len(items) {
		return gridCell{}, false
	}
	return items[h.gridCur.row], true
}

// currentGridEntry returns the entry under the cursor, or nil (a collapsed
// header is not an entry).
func (h *HomeScreen) currentGridEntry() *tui.ResourceEntry {
	if c, ok := h.focusedCell(); ok {
		return c.entry
	}
	return nil
}

// clampGridCursor keeps the cursor on a cell, moving to the nearest column
// that has any when its own is empty.
func (h *HomeScreen) clampGridCursor() {
	cols := h.buildColumns()
	h.gridCur.col = max(0, min(h.gridCur.col, len(cols)-1))
	if len(h.selectable(cols[h.gridCur.col])) == 0 {
		for d := 1; d < len(cols); d++ {
			for _, c := range []int{h.gridCur.col - d, h.gridCur.col + d} {
				if c >= 0 && c < len(cols) && len(h.selectable(cols[c])) > 0 {
					h.gridCur.col = c
					d = len(cols)
					break
				}
			}
		}
	}
	n := len(h.selectable(cols[h.gridCur.col]))
	h.gridCur.row = max(0, min(h.gridCur.row, n-1))
}

// focusWhere moves the cursor to the first selectable cell matching ok.
func (h *HomeScreen) focusWhere(ok func(gridCell) bool) bool {
	for c, col := range h.buildColumns() {
		for r, cell := range h.selectable(col) {
			if ok(cell) {
				h.gridCur = gridCursor{col: c, row: r}
				return true
			}
		}
	}
	return false
}

// refocus rebuilds the layout and puts the cursor back on the cell it was on,
// so a resize or a collapse does not move focus to a different entry.
func (h *HomeScreen) refocus(was gridCell, had bool) {
	if had && h.focusWhere(func(c gridCell) bool { return sameCell(c, was) }) {
		return
	}
	if had && h.focusWhere(func(c gridCell) bool { return c.header && c.cat == was.cat }) {
		return
	}
	h.clampGridCursor()
}

func sameCell(a, b gridCell) bool {
	if a.entry != nil || b.entry != nil {
		return a.entry != nil && b.entry != nil && a.entry.Key == b.entry.Key && a.cat == b.cat
	}
	return a.header && b.header && a.cat == b.cat
}

func (h *HomeScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		was, had := h.focusedCell()
		h.width, h.height, h.sized = msg.Width, msg.Height, true
		h.updateColumns()
		h.refocus(was, had)
		return h, nil

	case tea.KeyMsg:
		if cmd, ok := tui.BindingMap(h.Bindings()).Dispatch(msg); ok {
			return h, cmd
		}
		if h.filtering {
			return h.updateFilterMode(msg)
		}
		return h.updateGridMode(msg)
	}
	return h, nil
}

// focusKind is what the cursor is on.
type focusKind int

const (
	focusNone focusKind = iota
	focusEntry
	focusHeader // a collapsed category
	focusPin
)

func (h *HomeScreen) focusKind() focusKind {
	if h.filtering {
		if h.cursor >= 0 && h.cursor < len(h.filtered) {
			return focusEntry
		}
		return focusNone
	}
	if h.onPins {
		if h.pinCur >= 0 && h.pinCur < len(h.pins) {
			return focusPin
		}
		return focusNone
	}
	c, ok := h.focusedCell()
	switch {
	case !ok:
		return focusNone
	case c.entry != nil:
		return focusEntry
	}
	return focusHeader
}

// focusedEntry is the entry under the cursor in grid or filter mode.
func (h *HomeScreen) focusedEntry() (tui.ResourceEntry, bool) {
	if h.filtering {
		if h.cursor >= 0 && h.cursor < len(h.filtered) {
			return h.filtered[h.cursor], true
		}
		return tui.ResourceEntry{}, false
	}
	if e := h.currentGridEntry(); e != nil {
		return *e, true
	}
	return tui.ResourceEntry{}, false
}

// Bindings are the actions for the current mode and focus: each is enabled,
// and so advertised, only where it does something. While filtering, typed
// text owns every other key, so only enter and esc are bound.
func (h *HomeScreen) Bindings() []binding.Binding {
	fwd := func(m tea.KeyMsg) func() tea.Cmd {
		return func() tea.Cmd {
			if h.filtering {
				_, cmd := h.updateFilterMode(m)
				return cmd
			}
			_, cmd := h.updateGridMode(m)
			return cmd
		}
	}
	kind := h.focusKind()
	if h.filtering {
		return []binding.Binding{
			adv(groupNav, 90, "enter", "open", []string{"enter"}, fwd(tea.KeyMsg{Type: tea.KeyEnter}), func() bool { return kind == focusEntry }),
			adv(groupNav, 80, "esc", "clear filter", []string{"esc"}, fwd(tea.KeyMsg{Type: tea.KeyEsc}), nil),
		}
	}
	on := func(ok bool) func() bool { return func() bool { return ok } }

	openDesc := "open"
	if kind == focusHeader {
		openDesc = "expand"
	}
	bs := []binding.Binding{
		adv(groupNav, 90, "enter", openDesc, []string{"enter"}, fwd(tea.KeyMsg{Type: tea.KeyEnter}), on(kind != focusNone)),
		adv(groupNav, 80, "/", "filter", []string{"/"}, fwd(keyRune('/')), nil),
	}

	// h/l: columns in the grid, pins in the Pinned row.
	canL, canR := h.canMove(-1), h.canMove(1)
	sideDesc := "columns"
	if h.onPins {
		sideDesc = "pins"
	}
	left := func() tea.Cmd { h.moveSideways(-1); return nil }
	right := func() tea.Cmd { h.moveSideways(1); return nil }
	// Only the directions that move are advertised (and enabled).
	switch {
	case canL && canR:
		bs = append(bs, adv(groupNav, 60, "h/l", sideDesc, []string{"l", "right"}, right, nil), hid(left, nil, "h", "left"))
	case canR:
		bs = append(bs, adv(groupNav, 60, "l", sideDesc, []string{"l", "right"}, right, nil))
	case canL:
		bs = append(bs, adv(groupNav, 60, "h", sideDesc, []string{"h", "left"}, left, nil))
	}

	// b pins the focused entry or unpins the focused pin.
	switch {
	case kind == focusPin:
		bs = append(bs, adv(groupAct, 70, "b", "unpin", []string{"b"}, h.unpinFocused, nil))
	case kind == focusEntry:
		e, _ := h.focusedEntry()
		desc := "pin"
		if h.pinIndex(e.Key) >= 0 {
			desc = "unpin"
		}
		bs = append(bs, adv(groupAct, 70, "b", desc, []string{"b"}, func() tea.Cmd { return h.toggleEntryPin(e) }, nil))
	}
	if kind == focusPin {
		bs = append(bs,
			adv(groupAct, 55, "[", "pin earlier", []string{"["}, func() tea.Cmd { return h.movePin(-1) }, on(h.pinCur > 0)),
			adv(groupAct, 54, "]", "pin later", []string{"]"}, func() tea.Cmd { return h.movePin(1) }, on(h.pinCur < len(h.pins)-1)))
	}
	if kind == focusEntry || kind == focusHeader {
		desc := "collapse"
		if kind == focusHeader {
			desc = "expand"
		}
		bs = append(bs, adv(groupAct, 50, "z", desc, []string{"z"}, h.toggleCollapse, nil))
	}
	// d opened the dashboard before F2; it still does, and says where it went.
	bs = append(bs, hid(func() tea.Cmd {
		return tea.Sequence(flashCmd("Dashboard moved to F2", component.Warn),
			func() tea.Msg { return tui.PushScreenMsg{Screen: NewDashboardScreen()} })
	}, nil, "d"))
	return bs
}

// canMove reports whether h/l can move in direction dir right now.
func (h *HomeScreen) canMove(dir int) bool {
	if h.onPins {
		n := h.pinCur + dir
		return n >= 0 && n < len(h.pins)
	}
	cols := h.buildColumns()
	for c := h.gridCur.col + dir; c >= 0 && c < len(cols); c += dir {
		if len(h.selectable(cols[c])) > 0 {
			return true
		}
	}
	return false
}

func (h *HomeScreen) moveSideways(dir int) {
	if h.onPins {
		h.pinCur = max(0, min(h.pinCur+dir, len(h.pins)-1))
		return
	}
	cols := h.buildColumns()
	for c := h.gridCur.col + dir; c >= 0 && c < len(cols); c += dir {
		if len(h.selectable(cols[c])) > 0 {
			h.gridCur.col = c
			h.clampGridCursor()
			return
		}
	}
}

// updateFilterMode handles key events during filter mode (single-column flat cursor).
func (h *HomeScreen) updateFilterMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		h.filtering = false
		h.filter.Blur()
		h.filter.SetValue("")
		h.applyFilter()
		return h, nil
	case "enter":
		e, ok := h.focusedEntry()
		h.filtering = false
		h.filter.Blur()
		if ok {
			return h, h.resolver.OpenEntry(e)
		}
		return h, nil
	// Only the arrow keys (and ctrl+p/ctrl+n) move here. j and k are letters
	// someone is typing: treating them as navigation made "workday",
	// "workflows" or "kubernetes" impossible to type.
	case "up", "ctrl+p":
		h.moveCursor(-1)
		return h, nil
	case "down", "ctrl+n":
		h.moveCursor(1)
		return h, nil
	default:
		var cmd tea.Cmd
		h.filter, cmd = h.filter.Update(msg)
		h.applyFilter()
		return h, cmd
	}
}

// updateGridMode handles the keys that are plain navigation (not advertised).
func (h *HomeScreen) updateGridMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cols := h.buildColumns()
	items := h.selectable(cols[max(0, min(h.gridCur.col, len(cols)-1))])
	switch {
	case msg.String() == "enter":
		return h, h.openFocused()
	case key.Matches(msg, tui.ListKeyMap.Filter):
		h.filtering, h.onPins = true, false
		h.filter.SetValue("")
		h.applyFilter()
		return h, h.filter.Focus()
	case h.onPins:
		if key.Matches(msg, tui.NavKeyMap.Down) {
			h.onPins = false
		}
	case key.Matches(msg, tui.NavKeyMap.Up):
		if h.gridCur.row > 0 {
			h.gridCur.row--
		} else if len(h.pins) > 0 {
			h.onPins = true
			h.pinCur = max(0, min(h.pinCur, len(h.pins)-1))
		}
	case key.Matches(msg, tui.NavKeyMap.Down):
		if h.gridCur.row < len(items)-1 {
			h.gridCur.row++
		}
	case key.Matches(msg, tui.NavKeyMap.Top):
		h.gridCur.row = 0
	case key.Matches(msg, tui.NavKeyMap.Bottom):
		h.gridCur.row = max(0, len(items)-1)
	}
	return h, nil
}

// openFocused opens what the cursor is on: an entry or a pin, or expands a
// collapsed category.
func (h *HomeScreen) openFocused() tea.Cmd {
	switch h.focusKind() {
	case focusPin:
		return h.resolver.Open(PinDestination(h.pins[h.pinCur]))
	case focusEntry:
		e, _ := h.focusedEntry()
		return h.resolver.OpenEntry(e)
	case focusHeader:
		return h.toggleCollapse()
	}
	return nil
}

// toggleCollapse collapses the focused entry's category, or expands the
// focused collapsed one, keeping the cursor on that category.
func (h *HomeScreen) toggleCollapse() tea.Cmd {
	c, ok := h.focusedCell()
	if !ok {
		return nil
	}
	h.collapsed[c.cat] = !h.collapsed[c.cat]
	if h.collapsed[c.cat] {
		h.focusWhere(func(g gridCell) bool { return g.header && g.cat == c.cat })
	} else {
		h.focusWhere(func(g gridCell) bool { return g.entry != nil && g.cat == c.cat })
	}
	h.clampGridCursor()
	return nil
}

func (h *HomeScreen) moveCursor(delta int) {
	h.cursor = max(0, min(h.cursor+delta, len(h.filtered)-1))
}

func (h *HomeScreen) applyFilter() {
	query := strings.ToLower(strings.TrimSpace(h.filter.Value()))
	if query == "" {
		h.filtered = sortedByCategory(h.entries)
		h.cursor = 0
		return
	}

	var matched []tui.ResourceEntry
	for _, e := range h.entries {
		if filterScore(e, query) >= 0 {
			matched = append(matched, e)
		}
	}
	h.filtered = sortedByCategory(matched)
	// Results stay grouped by category, so the list order is fixed; the
	// cursor starts on the best match instead. Before, it started on the
	// first match, and "wor" opened Password Policies (passWORd) rather than
	// Workflows.
	best, bestScore := 0, -1
	for i, e := range h.filtered {
		if s := filterScore(e, query); s > bestScore {
			best, bestScore = i, s
		}
	}
	h.cursor = best
}

// filterScore ranks how well an entry matches a lower-cased query: -1 for no
// match, then substring of key or category < substring of name < start of a
// word in the name < start of the name < the whole name.
func filterScore(e tui.ResourceEntry, query string) int {
	name := strings.ToLower(e.DisplayName)
	switch {
	case name == query:
		return 4
	case strings.HasPrefix(name, query):
		return 3
	case strings.Contains(" "+name, " "+query) || strings.Contains(name, "("+query):
		return 2
	case strings.Contains(name, query):
		return 1
	case strings.Contains(strings.ToLower(e.Key), query) || strings.Contains(strings.ToLower(string(e.Category)), query):
		return 0
	}
	return -1
}

func (h *HomeScreen) View() string {
	if h.filtering {
		return h.viewFilterMode()
	}
	return h.viewGridMode()
}

// layoutWidth is the width to lay out in: the real one once known.
func (h *HomeScreen) layoutWidth() int {
	if h.width > 0 {
		return h.width
	}
	return minGridCols
}

func (h *HomeScreen) titleLine() string { return style.Title.Render("JumpCloud TUI") }

// viewFilterMode renders the single-column filtered list.
func (h *HomeScreen) viewFilterMode() string {
	w := h.layoutWidth()
	h.filter.Width = max(10, w-4)
	head := []string{h.titleLine(), style.Focus.Render("/") + " " + h.filter.View()}

	var body []string
	selLine := 0
	last := tui.Category("\x00")
	for i, e := range h.filtered {
		if e.Category != last {
			last = e.Category
			if len(body) > 0 {
				body = append(body, "")
			}
			body = append(body, h.headerLine(gridCell{cat: e.Category, header: true}, false, w))
		}
		if i == h.cursor {
			selLine = len(body)
		}
		body = append(body, h.entryLine(e, i == h.cursor, w))
	}
	if len(h.filtered) == 0 {
		body = append(body, style.DimRow.Render("  No matching resources"))
	}
	return h.fit(head, body, selLine, h.describeFocus())
}

// viewGridMode renders the Pinned row, the columns and the description.
func (h *HomeScreen) viewGridMode() string {
	w := h.layoutWidth()
	head := []string{h.titleLine()}
	if len(h.pins) > 0 {
		head = append(head, h.pinnedRow(w))
	}

	cols := h.buildColumns()
	colW := max(20, min(w/h.columns, maxColWidth)) // wider columns only push the markers away from the names
	rendered := make([][]string, len(cols))
	selLine, height := 0, 0
	for c, col := range cols {
		row := 0
		for _, cell := range col {
			selected := !h.onPins && c == h.gridCur.col && h.isFocusedCell(cols, c, cell)
			switch {
			case cell.spacer():
				rendered[c] = append(rendered[c], "")
			case cell.header:
				rendered[c] = append(rendered[c], h.headerLine(cell, selected, colW-2))
			default:
				rendered[c] = append(rendered[c], h.entryLine(*cell.entry, selected, colW-2))
			}
			if selected {
				selLine = row
			}
			row++
		}
		height = max(height, len(rendered[c]))
	}
	body := make([]string, height)
	for r := range body {
		var sb strings.Builder
		for c := range rendered {
			cell := ""
			if r < len(rendered[c]) {
				cell = rendered[c][r]
			}
			if c < len(rendered)-1 {
				cell += strings.Repeat(" ", max(0, colW-lipgloss.Width(cell)))
			}
			sb.WriteString(cell)
		}
		body[r] = strings.TrimRight(sb.String(), " ")
	}
	if len(h.filtered) == 0 {
		body = []string{style.DimRow.Render("  No matching resources")}
	}
	return h.fit(head, body, selLine, h.describeFocus())
}

// isFocusedCell is whether cell is the one gridCur points at in column c.
func (h *HomeScreen) isFocusedCell(cols [][]gridCell, c int, cell gridCell) bool {
	if cell.spacer() || (cell.header && !h.collapsed[cell.cat]) {
		return false
	}
	items := h.selectable(cols[c])
	return h.gridCur.row >= 0 && h.gridCur.row < len(items) && sameCell(items[h.gridCur.row], cell)
}

// fit composes the view inside the terminal height. The title always stays;
// the description line and extra head lines (filter input, Pinned row) are
// kept while at least three body rows remain, then dropped, so a short
// terminal shows the focused row rather than chrome. An unknown height uses
// the default window.
func (h *HomeScreen) fit(head, body []string, selLine int, foot string) string {
	return fitLines(h.height, h.sized, head, body, selLine, foot)
}

// fitLines is fit for any screen with a title, a body and a description.
func fitLines(height int, sized bool, head, body []string, selLine int, foot string) string {
	avail := height
	if !sized {
		avail = 1 + defaultWindowBudget
	}
	if avail <= 0 {
		return ""
	}
	if avail == 1 {
		return strings.Join(windowLines(body, selLine, 1), "\n")
	}
	const minBody = 3
	for avail-len(head)-btoi(foot != "") < minBody && (foot != "" || len(head) > 1) {
		if foot != "" {
			foot = ""
		} else {
			head = head[:len(head)-1]
		}
	}
	room := avail - len(head) - btoi(foot != "")
	lines := append(append([]string(nil), head...), windowLines(body, selLine, room)...)
	if foot != "" {
		lines = append(lines, foot)
	}
	return strings.Join(lines, "\n")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// headerLine renders a category header: the name, with a count and a marker
// while collapsed (and a focus gutter then, since it can be selected).
func (h *HomeScreen) headerLine(c gridCell, selected bool, w int) string {
	name := categoryTitle(c.cat)
	if !h.collapsed[c.cat] || h.filtering {
		return homeCategory.Render(ellipsize(name, w))
	}
	glyph := style.Glyphs().Focus
	text := fmt.Sprintf("%s %s (%d)", glyph, name, c.count)
	if selected {
		return style.SelectedRow.Render(padTo("> "+ellipsize(text, w-2), w))
	}
	return homeCategory.Render(ellipsize("  "+text, w))
}

// entryLine renders one entry: gutter, name cut to fit, and a right-hand
// marker, "ro" for read-only or a glyph for a sub-menu.
func (h *HomeScreen) entryLine(e tui.ResourceEntry, selected bool, w int) string {
	return entryRow(h.session, e, selected, w)
}

// entryRow is entryLine for any screen that lists registry entries.
func entryRow(sess *session.Session, e tui.ResourceEntry, selected bool, w int) string {
	const markerW = 2
	prefix, rowStyle := "  ", style.ResourceName
	if selected {
		prefix, rowStyle = "> ", style.SelectedRow
	}
	marker := ""
	switch {
	case len(e.SubMenu) > 0:
		marker = style.Glyphs().Focus
	case entryReadOnly(sess, e):
		marker = "ro"
	}
	nameW := w - lipgloss.Width(prefix) - 1 - markerW
	if nameW < 4 { // too narrow for a marker column
		return rowStyle.Render(ellipsize(prefix+safe(e.DisplayName), max(w, 1)))
	}
	name := rowStyle.Render(prefix + padTo(ellipsize(safe(e.DisplayName), nameW), nameW))
	return name + " " + style.ResourceVerbs.Render(padTo(marker, markerW))
}

// describeFocus is the one-line description of what is focused.
func (h *HomeScreen) describeFocus() string {
	w := h.layoutWidth()
	text := ""
	switch h.focusKind() {
	case focusEntry:
		e, _ := h.focusedEntry()
		text = safe(e.DisplayName) + ": " + safe(e.Describe())
		if entryReadOnly(h.session, e) {
			text += " Read-only."
		}
		if len(e.SubMenu) > 0 {
			text += " Enter opens the list."
		}
	case focusHeader:
		c, _ := h.focusedCell()
		text = fmt.Sprintf("%s: %d hidden. Enter or z expands.", categoryTitle(c.cat), c.count)
	case focusPin:
		text = h.describePin(h.pins[h.pinCur])
	}
	if text == "" {
		return ""
	}
	return style.Hint.Render(ellipsize(text, w))
}

// entryReadOnly labels an entry "ro" when nothing behind it can write: no
// write capability, or a session whose role or classified commands allow none.
// A write verb counts only when the same check the list uses would offer it.
func entryReadOnly(s *session.Session, e tui.ResourceEntry) bool {
	switch {
	case len(e.SubMenu) > 0:
		return false
	case !e.WriteCapable():
		return true
	case s == nil:
		return false
	case !s.Writable():
		return true
	case e.Authoring || (e.ListEndpoint == "" && e.ListFunc == nil && len(e.Schema.Verbs) == 0):
		return false // writes through screens of its own, gated where it writes
	}
	for _, v := range []string{"create", "update", "delete"} {
		if registryWriteAvailable(s, e, v) {
			return false
		}
	}
	return !(e.GraphSourceType != "" && writeAvailable(s, []string{"jc", "graph", "bind"}))
}

// writeAvailable checks the same path and policy used at execution.
func writeAvailable(s *session.Session, path []string) bool {
	class, ok := s.Class(strings.Join(path, " "))
	if !ok || (class != "mutating" && class != "destructive") {
		return false
	}
	return s.Check(session.NewAction(path, []string{"preview"}, []byte("{}"))) == nil
}
