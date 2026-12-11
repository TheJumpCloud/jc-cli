package screen

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// listQuery is the committed query of a list. Its identity keys the page
// cache, the continuation guard and stale-reply detection, so a reply for any
// other query is never applied.
type listQuery struct {
	Search  string
	Filters []filter.Expression
	Sort    string // "field" or "-field"
}

func (q listQuery) identity() string {
	var b strings.Builder
	fmt.Fprintf(&b, "s=%q", q.Search)
	for _, f := range q.Filters {
		fmt.Fprintf(&b, "|%q:%s:%q", f.Field, f.Operator, f.Value)
	}
	return b.String()
}

// filtered reports whether a search or filter is committed.
func (q listQuery) filtered() bool { return q.Search != "" || len(q.Filters) > 0 }

// text is the query as the filter prompt would show it.
func (q listQuery) text() string {
	var parts []string
	for _, f := range q.Filters {
		parts = append(parts, f.Field+component.OperatorSymbol(f.Operator)+f.Value)
	}
	if q.Search != "" {
		parts = append(parts, "~"+q.Search)
	}
	return strings.Join(parts, " ")
}

// Destination query text (the one encoding of session.Destination.Query).
// One chip per line, each exactly what the filter prompt accepts: "~term" or
// "field:op:value" with op one of eq ne gt gte lt lte. A backslash, LF or CR
// inside a chip is written \\, \n, \r so a chip never spans lines. Chips are
// trimmed, so edge whitespace is not part of a value (the prompt trims too).
// The list, pins, the dashboard and every Wave 5 opener build and read this
// text only through the two functions below.

var chipEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`)

func unescapeChip(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 'r':
				b.WriteByte('\r')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// EncodeDestinationQuery is the canonical Destination.Query for a search and
// filters: the filter chips in order, then the search chip.
func EncodeDestinationQuery(search string, filters []filter.Expression) string {
	var lines []string
	for _, f := range filters {
		lines = append(lines, chipEscaper.Replace(f.Field+":"+f.Operator+":"+f.Value))
	}
	if search != "" {
		lines = append(lines, chipEscaper.Replace("~"+search))
	}
	return strings.Join(lines, "\n")
}

// ParseDestinationQuery reads Destination.Query. It accepts everything the
// filter prompt does per line (so "os=macOS" and a bare word also work) and
// returns at most one search. fields, when non-empty, restricts filter fields;
// pass nil to check syntax only. A control character in a chip, or a second
// search chip, is an error: the text is never silently reinterpreted.
func ParseDestinationQuery(text string, fields []string) (search string, filters []filter.Expression, err error) {
	for _, line := range strings.Split(text, "\n") {
		line = unescapeChip(strings.TrimSpace(line))
		if strings.ContainsFunc(line, unicode.IsControl) {
			return "", nil, fmt.Errorf("saved query %q: a control character cannot be part of a query", line)
		}
		q := component.ParseQueryInput(line, fields)
		switch q.Kind {
		case component.QuerySearch:
			if search != "" {
				return "", nil, fmt.Errorf("saved query %q: only one search term is allowed", line)
			}
			search = q.Search
		case component.QueryFilter:
			filters = append(filters, q.Filter)
		case component.QueryMalformed:
			return "", nil, fmt.Errorf("saved query %q: %s", line, q.Err)
		}
	}
	return search, filters, nil
}

// DestinationFromPin is the navigation intent of a saved query pin.
func DestinationFromPin(p config.Pin) session.Destination {
	var fs []filter.Expression
	for _, f := range p.Filters {
		fs = append(fs, filter.Expression{Field: f.Field, Operator: f.Op, Value: f.Value})
	}
	return session.Destination{Resource: p.Resource, Query: EncodeDestinationQuery(p.Search, fs), Sort: p.Sort}
}

// pinScopeOf is the effective session a scoped pin belongs to.
func pinScopeOf(s *session.Session) config.PinScope {
	if s == nil {
		return config.PinScope{}
	}
	return config.PinScope{Profile: s.Profile(), OrgID: s.OrgID(), Region: s.Hosts().Region}
}

// queryPin builds the pin for q. Validation (credential-looking fields, scope)
// is the pin store's; its error is shown to the user as is.
func queryPin(scope config.PinScope, resource, display string, q listQuery) config.Pin {
	var fs []config.PinFilter
	for _, f := range q.Filters {
		fs = append(fs, config.PinFilter{Field: f.Field, Op: f.Operator, Value: f.Value})
	}
	label := strings.TrimSpace(display + ": " + q.text())
	if q.text() == "" {
		label = display + ": sorted " + q.Sort
	}
	label = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, label)
	if utf8.RuneCountInString(label) > 80 {
		label = string([]rune(label)[:79]) + "…"
	}
	return config.QueryPin(scope, resource, label, q.Search, fs, q.Sort)
}

// savePinned appends p to the scope's pins. added is false when it was there.
func savePinned(scope config.PinScope, p config.Pin) (added bool, err error) {
	if err := p.Validate(); err != nil {
		return false, err
	}
	pins, err := pinLoader(scope)
	if err != nil {
		return false, err
	}
	for _, e := range pins {
		if e.ID == p.ID {
			return false, nil
		}
	}
	return true, pinSaver(scope, append(pins, p))
}

// --- local matching (preview, and the committed match when the server cannot filter)

func rawText(v json.RawMessage) string {
	if len(v) == 0 || string(v) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	return strings.Trim(string(v), `"`)
}

// fieldRaw reads a top-level or dotted-path field.
func fieldRaw(obj map[string]json.RawMessage, path string) (json.RawMessage, bool) {
	if v, ok := obj[path]; ok {
		return v, true
	}
	head, rest, ok := strings.Cut(path, ".")
	if !ok {
		return nil, false
	}
	var inner map[string]json.RawMessage
	if v, ok := obj[head]; !ok || json.Unmarshal(v, &inner) != nil {
		return nil, false
	}
	return fieldRaw(inner, rest)
}

func matchExpr(obj map[string]json.RawMessage, e filter.Expression) bool {
	raw, ok := fieldRaw(obj, e.Field)
	if !ok {
		return e.Operator == "ne"
	}
	got, want := rawText(raw), e.Value
	cmp := compareText(got, want)
	switch e.Operator {
	case "eq":
		return strings.EqualFold(got, want)
	case "ne":
		return !strings.EqualFold(got, want)
	case "gt":
		return cmp > 0
	case "gte":
		return cmp >= 0
	case "lt":
		return cmp < 0
	case "lte":
		return cmp <= 0
	}
	return false
}

// compareText orders numbers numerically, RFC 3339 times by instant, and
// anything else case-insensitively.
func compareText(a, b string) int {
	if x, err := strconv.ParseFloat(a, 64); err == nil {
		if y, err := strconv.ParseFloat(b, 64); err == nil {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	if x, err := time.Parse(time.RFC3339Nano, a); err == nil {
		if y, err := time.Parse(time.RFC3339Nano, b); err == nil {
			return x.Compare(y)
		}
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

// matchLocal keeps the rows matching every filter and the search term.
func matchLocal(rows []json.RawMessage, search string, filters []filter.Expression) []json.RawMessage {
	if search != "" {
		rows = tui.MatchRows(rows, search)
	}
	if len(filters) == 0 {
		return rows
	}
	out := make([]json.RawMessage, 0, len(rows))
	for _, r := range rows {
		var obj map[string]json.RawMessage
		if json.Unmarshal(r, &obj) != nil {
			continue
		}
		ok := true
		for _, f := range filters {
			ok = ok && matchExpr(obj, f)
		}
		if ok {
			out = append(out, r)
		}
	}
	return out
}

// sortLocal orders a copy of rows by field. Each row is parsed once, missing
// values sort last, and a column of only numbers sorts numerically. It runs on
// data and sort changes, never per frame.
func sortLocal(rows []json.RawMessage, field string, desc bool) []json.RawMessage {
	if len(rows) == 0 || field == "" {
		return rows
	}
	type keyed struct {
		row json.RawMessage
		val string
		ok  bool
		num float64
	}
	items := make([]keyed, len(rows))
	numeric := true
	for i, r := range rows {
		var obj map[string]json.RawMessage
		_ = json.Unmarshal(r, &obj)
		raw, _ := fieldRaw(obj, field)
		v := rawText(raw)
		items[i] = keyed{row: r, val: strings.ToLower(v), ok: v != ""}
		if items[i].ok {
			n, err := strconv.ParseFloat(v, 64)
			items[i].num = n
			numeric = numeric && err == nil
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
		c := strings.Compare(a.val, b.val)
		if numeric {
			c = 0
			if a.num < b.num {
				c = -1
			} else if a.num > b.num {
				c = 1
			}
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
	out := make([]json.RawMessage, len(items))
	for i, it := range items {
		out[i] = it.row
	}
	return out
}
