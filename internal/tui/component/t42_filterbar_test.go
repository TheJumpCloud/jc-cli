package component

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestT42ParseQueryInput(t *testing.T) {
	fields := []string{"username", "email", "department", "created"}
	cases := []struct {
		in   string
		kind QueryKind
		want string // search term, "field op value", or an error fragment
	}{
		{"", QueryEmpty, ""},
		{"alice", QuerySearch, "alice"},
		{"alice smith", QuerySearch, "alice smith"},
		{"alice@example.com", QuerySearch, "alice@example.com"},
		{"~department=x", QuerySearch, "department=x"},
		{"~", QueryMalformed, "needs a search term"},
		{"department=Eng", QueryFilter, "department eq Eng"},
		{"department:Eng", QueryFilter, "department eq Eng"},
		{"department:eq:Eng", QueryFilter, "department eq Eng"},
		{"department:ne:Eng", QueryFilter, "department ne Eng"},
		{"department!=Eng", QueryFilter, "department ne Eng"},
		{"created>=2024-01-01", QueryFilter, "created gte 2024-01-01"},
		{"created<2024-01-01", QueryFilter, "created lt 2024-01-01"},
		{"email:a=b", QueryFilter, "email eq a=b"},
		{"email:contains:x", QueryMalformed, "unknown operator"},
		{"department=", QueryMalformed, "missing value"},
		{"department:", QueryMalformed, "missing value"},
		{"=Eng", QueryMalformed, "missing field"},
		{"depratment=Eng", QueryMalformed, "unknown field"},
		{"10:30", QuerySearch, "10:30"},
		{"a b=c", QueryMalformed, "not a field name"},
	}
	for _, c := range cases {
		q := ParseQueryInput(c.in, fields)
		if q.Kind != c.kind {
			t.Errorf("%q: kind %v, want %v (%+v)", c.in, q.Kind, c.kind, q)
			continue
		}
		var got string
		switch q.Kind {
		case QuerySearch:
			got = q.Search
		case QueryFilter:
			got = q.Filter.Field + " " + q.Filter.Operator + " " + q.Filter.Value
		case QueryMalformed:
			if !strings.Contains(q.Err, c.want) {
				t.Errorf("%q: err %q lacks %q", c.in, q.Err, c.want)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%q: got %q want %q", c.in, got, c.want)
		}
	}
	// Without a schema any field is accepted.
	if q := ParseQueryInput("anything=1", nil); q.Kind != QueryFilter {
		t.Errorf("no schema: %+v", q)
	}
}

func t42Key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func typeInto(f *FilterBar, s string) {
	for _, r := range s {
		*f, _ = f.Update(t42Key(string(r)))
	}
}

func TestT42FilterBarChipsBackspaceAndTab(t *testing.T) {
	f := NewFilterBar()
	f.Fields = []string{"username", "department", "email"}
	f.Width = 60
	f.Focus()

	typeInto(&f, "dep")
	if got := f.Suggestions(); len(got) != 1 || got[0] != "department" {
		t.Fatalf("suggestions %v", got)
	}
	f, _ = f.Update(t42Key("tab"))
	if f.Value() != "department=" {
		t.Fatalf("tab completed to %q", f.Value())
	}
	typeInto(&f, "Eng")
	var cmd tea.Cmd
	f, cmd = f.Update(t42Key("enter"))
	if cmd == nil {
		t.Fatal("enter produced no change")
	}
	if m, ok := cmd().(FilterChangedMsg); !ok || len(m.Filters) != 1 {
		t.Fatalf("change msg %T", cmd())
	}
	typeInto(&f, "~alice")
	f, _ = f.Update(t42Key("enter"))
	if got := strings.Join(f.ChipText(), " "); got != "department=Eng ~alice" {
		t.Fatalf("chips %q", got)
	}
	// Backspace in text deletes text; on an empty input it removes the last chip.
	typeInto(&f, "x")
	f, cmd = f.Update(t42Key("backspace"))
	if cmd != nil && len(f.ChipText()) != 2 {
		t.Fatal("backspace with text removed a chip")
	}
	f, cmd = f.Update(t42Key("backspace"))
	if cmd == nil || strings.Join(f.ChipText(), " ") != "department=Eng" || f.SearchTerm() != "" {
		t.Fatalf("empty backspace: chips %v", f.ChipText())
	}
	if m := cmd().(FilterChangedMsg); m.SearchTerm != "" || len(m.Filters) != 1 {
		t.Fatalf("msg %+v", m)
	}
	// Malformed input stays in the prompt with an inline error.
	typeInto(&f, "nope=1")
	f, cmd = f.Update(t42Key("enter"))
	if cmd != nil || !strings.Contains(f.View(), "unknown field") || f.Value() != "nope=1" {
		t.Fatalf("malformed not reported inline:\n%s", f.View())
	}
}

func TestT42FilterBarViewFitsWidth(t *testing.T) {
	f := NewFilterBar()
	f.Width = 30
	f.SetQuery("a-very-long-search-term-that-cannot-fit", nil)
	f.Focus()
	typeInto(&f, strings.Repeat("x", 80))
	for _, line := range strings.Split(f.View(), "\n") {
		if w := len([]rune(stripANSI(line))); w > 30 {
			t.Errorf("line %q is %d cells wide", line, w)
		}
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == 0x1b:
			in = true
		case in && r == 'm':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}
