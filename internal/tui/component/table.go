package component

import (
	"encoding/json"
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"time"

	"github.com/charmbracelet/x/ansi"
	"sort"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
)

// sampleRows is how many leading rows size the columns.
const sampleRows = 100

var hashSeed = maphash.MakeSeed()

// Alignment controls cell alignment.
type Alignment uint8

const (
	AlignLeft Alignment = iota
	AlignRight
	AlignCenter
)

// SortType selects the raw value comparator. SortNone disables sorting.
type SortType uint8

const (
	SortNone SortType = iota
	SortText
	SortNumber
	SortTime
	SortBool
)

// Column describes a JSON field. Renderer receives the raw JSON value.
type Column struct {
	Key, Title     string
	MinWidth, Flex int
	Align          Alignment
	Renderer       func(json.RawMessage) string // output is untrusted; the Table sanitizes it
	Sort           SortType
}

// Table renders JSON rows. Columns and Rows remain the legacy adapter; Specs
// takes precedence when set. HorizontalOffset counts non-frozen columns.
type Table struct {
	Columns                       []string
	Specs                         []Column
	Rows                          []json.RawMessage
	Cursor, Offset, Width, Height int
	SortField                     string
	SortDesc                      bool
	HorizontalOffset              int
	Marks                         map[int]bool
	// Revision should change when a renderer's external state changes.
	Revision     uint64
	cachedWidths []int
	cacheKey     uint64
	rowsID       []rowID
	rowsRev      uint64
	rowsSum      uint64
}

// rowID is one row's slice header (backing array and length), so a replaced
// row is noticed without rehashing its bytes.
type rowID struct {
	ptr *byte
	n   int
}

func (t *Table) columns() []Column {
	if len(t.Specs) > 0 {
		return t.Specs
	}
	cols := make([]Column, len(t.Columns))
	for i, k := range t.Columns {
		cols[i] = Column{Key: k, Title: k}
	}
	return cols
}
func (t *Table) MoveCursor(delta int) {
	t.Cursor += delta
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	if t.Cursor >= len(t.Rows) {
		t.Cursor = len(t.Rows) - 1
	}
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	t.keepVisible()
}
func (t *Table) keepVisible() {
	if t.Cursor >= len(t.Rows) {
		t.Cursor = len(t.Rows) - 1
	}
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	if t.Offset < 0 {
		t.Offset = 0
	}
	if t.Cursor < t.Offset {
		t.Offset = t.Cursor
	}
	if t.Height > 0 && t.Cursor >= t.Offset+t.Height {
		t.Offset = t.Cursor - t.Height + 1
	}
}
func (t *Table) GoToTop() { t.Cursor = 0; t.Offset = 0 }
func (t *Table) GoToBottom() {
	t.Cursor = len(t.Rows) - 1
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	t.keepVisible()
}
func (t *Table) SelectedRow() json.RawMessage {
	if t.Cursor < 0 || t.Cursor >= len(t.Rows) {
		return nil
	}
	return t.Rows[t.Cursor]
}

// ScrollHorizontal scrolls whole columns, keeping the first frozen.
func (t *Table) ScrollHorizontal(delta int) {
	t.HorizontalOffset += delta
	if t.HorizontalOffset < 0 {
		t.HorizontalOffset = 0
	}
	n := len(t.columns()) - 2
	if n < 0 {
		n = 0
	}
	if t.HorizontalOffset > n {
		t.HorizontalOffset = n
	}
}

// RowAt maps table-local coordinates to a row index. The header has two lines.
func (t *Table) RowAt(x, y int) (int, bool) {
	if x < 0 || x >= t.Width || y < 2 {
		return 0, false
	}
	row := t.Offset + y - 2
	if row < 0 || row >= len(t.Rows) || (t.Height > 0 && y-2 >= t.Height) {
		return 0, false
	}
	return row, true
}

// SortRows sorts a private copy by raw values; missing values always come last.
func (t *Table) SortRows(key string, desc bool) {
	var col Column
	found := false
	for _, c := range t.columns() {
		if c.Key == key && c.Sort != SortNone {
			col = c
			found = true
			break
		}
	}
	if !found {
		return
	}
	// Decorate once: parsing JSON inside the comparator costs O(n log n) parses.
	type keyed struct {
		row json.RawMessage
		val string
		num float64
		ok  bool
	}
	items := make([]keyed, len(t.Rows))
	for i, r := range t.Rows {
		var f map[string]json.RawMessage
		_ = json.Unmarshal(r, &f)
		v, ok := sortValue(f[key], col.Sort)
		items[i] = keyed{row: r, val: v, ok: ok}
		if ok && col.Sort == SortNumber {
			items[i].num, _ = strconv.ParseFloat(v, 64)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.ok != b.ok {
			return a.ok
		}
		if !a.ok {
			return false
		}
		cmp := strings.Compare(a.val, b.val)
		if col.Sort == SortNumber {
			cmp = 0
			if a.num < b.num {
				cmp = -1
			} else if a.num > b.num {
				cmp = 1
			}
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
	rows := make([]json.RawMessage, len(items))
	for i, it := range items {
		rows[i] = it.row
	}
	t.Rows = rows
	t.SortField = key
	t.SortDesc = desc
}
func sortValue(raw json.RawMessage, typ SortType) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	s := jsonValueToString(raw)
	if s == "" {
		return "", false
	}
	switch typ {
	case SortNumber:
		v, e := strconv.ParseFloat(s, 64)
		if e != nil || math.IsNaN(v) {
			return "", false
		}
	case SortTime:
		v, e := time.Parse(time.RFC3339Nano, s)
		if e != nil {
			return "", false
		}
		s = v.UTC().Format("2006-01-02T15:04:05.000000000Z")
	case SortBool:
		v, e := strconv.ParseBool(s)
		if e != nil {
			return "", false
		}
		s = strconv.FormatBool(v)
	}
	return s, true
}

// SemanticBool renders a boolean using caller-provided labels.
func SemanticBool(raw json.RawMessage, yes, no string) string {
	s, ok := sortValue(raw, SortBool)
	if !ok {
		return jsonValueToString(raw)
	}
	if s == "true" {
		return yes
	}
	return no
}

// RelativeTime formats an RFC3339 value relative to now.
func RelativeTime(raw json.RawMessage, now time.Time) string {
	s, ok := sortValue(raw, SortTime)
	if !ok {
		return jsonValueToString(raw)
	}
	v, _ := time.Parse(time.RFC3339Nano, s)
	d := now.Sub(v)
	if d < 0 {
		return "in " + timeDuration(-d)
	}
	return timeDuration(d) + " ago"
}
func timeDuration(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	default:
		return fmt.Sprintf("%ds", int(d/time.Second))
	}
}

// cellValue returns terminal-safe text: row data and Renderer output are
// untrusted, so controls are stripped before any width is measured.
func cellValue(c Column, raw json.RawMessage) string {
	if c.Renderer != nil {
		return SanitizeTerminalText(c.Renderer(raw))
	}
	return SanitizeTerminalText(jsonValueToString(raw))
}

// shownCol is one column the current width actually draws, and its drawn width.
type shownCol struct{ col, width int }

// layout decides which columns fit: the frozen first column, then the columns
// from the horizontal offset on, each as wide as the room left allows. View
// draws exactly this list, and VisibleColumns counts it.
func (t *Table) layout(cols []Column, widths []int) (gutter int, bar bool, shown []shownCol) {
	// Reserve a cell each for focus and marks, even when no marks exist.
	gutter = 2
	if gutter > t.Width {
		gutter = t.Width
	}
	avail := t.Width - gutter
	bar = t.Height > 0 && len(t.Rows) > t.Height && avail > 1
	if bar {
		avail-- // scrollbar
	}
	indices := []int{0}
	start := 1 + t.HorizontalOffset
	if start < 1 {
		start = 1
	}
	if start >= len(cols) {
		start = len(cols) - 1
	}
	if start < 1 {
		start = 1
	}
	for i := start; i < len(cols); i++ {
		indices = append(indices, i)
	}
	remaining := avail
	for pos, i := range indices {
		if remaining <= 0 {
			break
		}
		if pos > 0 {
			if remaining <= 2 {
				break
			}
			remaining -= 2
		}
		w := widths[i]
		if pos == 0 && len(indices) > 1 && remaining > 3 && w > remaining-3 {
			w = remaining - 3
		}
		if w > remaining {
			w = remaining
		}
		shown = append(shown, shownCol{i, w})
		remaining -= w
	}
	return gutter, bar, shown
}

// VisibleColumns is how many columns the table draws at its current width and
// horizontal offset (the frozen first column included).
func (t *Table) VisibleColumns() int {
	cols := t.columns()
	if len(cols) == 0 || t.Width <= 0 {
		return 0
	}
	t.keepVisible()
	_, _, shown := t.layout(cols, t.computeColumnWidths())
	return len(shown)
}

func (t *Table) View() string {
	cols := t.columns()
	if len(cols) == 0 || t.Width <= 0 {
		return ""
	}
	t.keepVisible()
	widths := t.computeColumnWidths()
	gutter, bar, shown := t.layout(cols, widths)
	render := func(fields map[string]json.RawMessage, header bool) string {
		var b strings.Builder
		for pos, sc := range shown {
			i, w := sc.col, sc.width
			if pos > 0 {
				b.WriteString("  ")
			}
			c := cols[i]
			var s string
			if header {
				s = SanitizeTerminalText(c.Title)
				if s == "" {
					s = SanitizeTerminalText(c.Key)
				}
				suffix := ""
				if c.Key == t.SortField {
					suffix = " ^"
					if t.SortDesc {
						suffix = " v"
					}
				} else if c.Sort != SortNone {
					suffix = " +"
				}
				if lipgloss.Width(suffix) < w {
					s = truncateToWidth(s, w-lipgloss.Width(suffix)) + suffix
				}
			} else {
				s = cellValue(c, fields[c.Key])
			}
			s = truncateToWidth(s, w)
			padding := w - lipgloss.Width(s)
			if padding < 0 {
				padding = 0
			}
			switch c.Align {
			case AlignRight:
				s = strings.Repeat(" ", padding) + s
			case AlignCenter:
				l := padding / 2
				s = strings.Repeat(" ", l) + s + strings.Repeat(" ", padding-l)
			default:
				s += strings.Repeat(" ", padding)
			}
			b.WriteString(s)
		}
		return b.String()
	}
	prefix := strings.Repeat(" ", gutter)
	header := prefix + render(nil, true)
	// Position is included only where it fits, without displacing columns.
	pos := fmt.Sprintf(" %d/%d", t.Cursor+1, len(t.Rows))
	if len(t.Rows) == 0 {
		pos = " 0/0"
	}
	if lipgloss.Width(header)+len(pos) <= t.Width {
		header += pos
	}
	var b strings.Builder
	b.WriteString(style.TableHeader.Render(header))
	b.WriteByte('\n')
	end := len(t.Rows)
	if t.Height > 0 && t.Offset+t.Height < end {
		end = t.Offset + t.Height
	}
	for i := t.Offset; i < end; i++ {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(t.Rows[i], &fields)
		g := ""
		if gutter > 0 {
			if i == t.Cursor {
				g = style.Glyphs().Selected
			} else {
				g = " "
			}
		}
		if gutter > 1 {
			if t.Marks[i] {
				g += "*"
			} else {
				g += " "
			}
		}
		line := g + render(fields, false)
		if bar {
			line = padToWidth(line, t.Width-1)
			marker := "."
			if t.Height == 1 || i-t.Offset == t.Offset*(t.Height-1)/(len(t.Rows)-t.Height) {
				marker = "#"
			}
			line += marker
		}
		if i == t.Cursor {
			line = style.Selected.Render(line)
		} else {
			line = style.NormalRow.Render(line)
		}
		b.WriteString(line)
		if i < end-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func idOf(r json.RawMessage) rowID {
	if len(r) == 0 {
		return rowID{}
	}
	return rowID{&r[0], len(r)}
}

func (t *Table) computeColumnWidths() []int {
	cols := t.columns()
	if len(cols) == 0 {
		return nil
	}
	var h maphash.Hash
	h.SetSeed(hashSeed)
	fmt.Fprintf(&h, "%d/%d/%s/%t/", t.Width, t.Revision, style.Glyphs().Selected, style.Plain())
	for _, c := range cols {
		fmt.Fprintf(&h, "%s/%s/%d/%d/%d/%d/%p/", c.Key, c.Title, c.MinWidth, c.Flex, c.Align, c.Sort, c.Renderer)
	}
	// Widths read only the first sampleRows rows. Their bytes are rehashed only
	// when a row's slice header, the row count or Revision changed.
	// shortcut: bytes mutated inside a row are invisible here; bump Revision.
	sample := t.Rows[:min(len(t.Rows), sampleRows)]
	same := t.rowsSum != 0 && t.rowsRev == t.Revision && len(t.rowsID) == len(sample)
	for i := 0; same && i < len(sample); i++ {
		same = t.rowsID[i] == idOf(sample[i])
	}
	if !same {
		var rh maphash.Hash
		rh.SetSeed(hashSeed)
		t.rowsID = t.rowsID[:0]
		for _, row := range sample {
			rh.Write(row)
			rh.WriteByte(0)
			t.rowsID = append(t.rowsID, idOf(row))
		}
		t.rowsSum, t.rowsRev = rh.Sum64()|1, t.Revision
	}
	fmt.Fprintf(&h, "%d/", t.rowsSum)
	key := h.Sum64()
	if t.cachedWidths != nil && key == t.cacheKey {
		return t.cachedWidths
	}
	widths := make([]int, len(cols))
	for i, c := range cols {
		title := SanitizeTerminalText(c.Title)
		if title == "" {
			title = SanitizeTerminalText(c.Key)
		}
		widths[i] = lipgloss.Width(title) + 2
		if widths[i] < c.MinWidth {
			widths[i] = c.MinWidth
		}
		if widths[i] < 1 {
			widths[i] = 1
		}
	}
	for _, row := range t.Rows[:min(len(t.Rows), sampleRows)] {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(row, &fields)
		for i, c := range cols {
			w := lipgloss.Width(cellValue(c, fields[c.Key]))
			if w > widths[i] {
				widths[i] = w
			}
		}
	}
	// Limit oversized columns, but preserve declared minima.
	capWidth := t.Width * 2 / len(cols)
	if capWidth < 10 {
		capWidth = 10
	}
	for i, c := range cols {
		limit := capWidth
		if c.MinWidth > limit {
			limit = c.MinWidth
		}
		if widths[i] > limit {
			widths[i] = limit
		}
	}
	// Flex consumes unused space only; columns remain scrollable when they exceed it.
	available := t.Width - 2 - 2*(len(cols)-1)
	total, flex := 0, 0
	for i, c := range cols {
		total += widths[i]
		if c.Flex > 0 {
			flex += c.Flex
		}
	}
	if available > total && flex > 0 {
		extra := available - total
		for i, c := range cols {
			if c.Flex > 0 {
				add := extra * c.Flex / flex
				widths[i] += add
				extra -= add
				flex -= c.Flex
			}
		}
	}
	t.cachedWidths = widths
	t.cacheKey = key
	return widths
}

// extractFields parses a JSON object into a flat map of string values.
func extractFields(data json.RawMessage) map[string]string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil
	}

	fields := make(map[string]string, len(obj))
	for k, v := range obj {
		fields[k] = jsonValueToString(v)
	}
	return fields
}

// flattenWhitespace replaces newlines and tabs with spaces and collapses runs.
func flattenWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// jsonValueToString converts a JSON value to a single-line display string.
func jsonValueToString(v json.RawMessage) string {
	if len(v) == 0 {
		return ""
	}

	// Try string first (most common).
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return flattenWhitespace(s)
	}

	// Try bool.
	var b bool
	if err := json.Unmarshal(v, &b); err == nil {
		if b {
			return "true"
		}
		return "false"
	}

	// Try number.
	var n json.Number
	if err := json.Unmarshal(v, &n); err == nil {
		return n.String()
	}

	// Check for null.
	if string(v) == "null" {
		return ""
	}

	// Array or object — show compact form.
	return string(v)
}

func truncateToWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	return ansi.Truncate(s, maxWidth, "~")
}

func padToWidth(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

// ExtractColumnNames returns sorted field names from a JSON object.
// Useful for deriving table columns when no defaults are defined.
func ExtractColumnNames(data json.RawMessage) []string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil
	}
	names := make([]string, 0, len(obj))
	for k := range obj {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// ExtractID extracts the ID field value from a JSON row.
func ExtractID(data json.RawMessage, idField string) string {
	fields := extractFields(data)
	if fields == nil {
		return ""
	}
	return fields[idField]
}

// ExtractName extracts the name field value from a JSON row.
func ExtractName(data json.RawMessage, nameField string) string {
	fields := extractFields(data)
	if fields == nil {
		return ""
	}
	return fields[nameField]
}

// FormatCount returns a human-readable count string.
func FormatCount(count, total int) string {
	if total > 0 && total != count {
		return fmt.Sprintf("%d of %d", count, total)
	}
	return fmt.Sprintf("%d", count)
}
