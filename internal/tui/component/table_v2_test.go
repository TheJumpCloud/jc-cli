package component

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestTableV2CacheIdentity(t *testing.T) {
	t1 := &Table{Columns: []string{"a"}, Rows: []json.RawMessage{json.RawMessage(`{"a":"x","b":"longer"}`)}, Width: 80}
	a := t1.computeColumnWidths()
	if &a[0] != &t1.computeColumnWidths()[0] {
		t.Fatal("cache missed")
	}
	t1.Columns[0] = "b"
	b := t1.computeColumnWidths()
	if &a[0] == &b[0] || b[0] <= a[0] {
		t.Fatal("column change missed")
	}
	t1.Rows[0] = json.RawMessage(`{"b":"much much longer value"}`)
	c := t1.computeColumnWidths()
	if &b[0] == &c[0] || c[0] <= b[0] {
		t.Fatal("row change missed")
	}
}
func TestTableV2CellsAndScroll(t *testing.T) {
	t.Setenv("JC_TUI_ASCII", "1")
	for _, s := range []string{"中文ab", "e\u0301abc", "👩‍💻abc", "\x1b[31m中文ab\x1b[0m"} {
		for w := 1; w <= 3; w++ {
			got := truncateToWidth(s, w)
			if lipgloss.Width(got) > w || !utf8.ValidString(ansi.Strip(got)) {
				t.Fatalf("%q %d => %q", s, w, got)
			}
		}
	}
	cols := make([]Column, 30)
	row := json.RawMessage(`{"c0":"fixed","c29":"last"}`)
	for i := range cols {
		cols[i] = Column{Key: fmt.Sprintf("c%d", i), Title: fmt.Sprintf("c%d", i)}
	}
	tbl := &Table{Specs: cols, Rows: []json.RawMessage{row}, Width: 22, Height: 1}
	tbl.ScrollHorizontal(28)
	view := tbl.View()
	if !strings.Contains(view, "fixed") || !strings.Contains(view, "last") {
		t.Fatal(view)
	}
	for _, line := range strings.Split(view, "\n") {
		if lipgloss.Width(line) > tbl.Width {
			t.Fatal(line)
		}
	}
	for w := 1; w <= 3; w++ {
		tbl.Width = w
		for _, line := range strings.Split(tbl.View(), "\n") {
			if lipgloss.Width(line) > w {
				t.Fatalf("width %d: %q", w, line)
			}
		}
	}
}
func TestTableV2SortingAndVisibility(t *testing.T) {
	rows := []json.RawMessage{json.RawMessage(`{"n":10}`), json.RawMessage(`{"n":2}`), json.RawMessage(`{}`)}
	tbl := &Table{Specs: []Column{{Key: "n", Sort: SortNumber}}, Rows: rows, Width: 15, Height: 1}
	tbl.SortRows("n", false)
	if string(tbl.Rows[0]) != `{"n":2}` || string(rows[0]) != `{"n":10}` {
		t.Fatal(tbl.Rows, rows)
	}
	tbl.GoToBottom()
	if tbl.Offset != 2 {
		t.Fatal(tbl.Offset)
	}
	tbl.MoveCursor(-2)
	if tbl.Offset != 0 {
		t.Fatal(tbl.Offset)
	}
	if i, ok := tbl.RowAt(0, 2); !ok || i != 0 {
		t.Fatal(i, ok)
	}
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JC_TUI_ASCII", "1")
	if !strings.Contains(tbl.View(), ">") {
		t.Fatal(tbl.View())
	}
	if RelativeTime(json.RawMessage(`"2020-01-01T00:00:00Z"`), time.Date(2020, 1, 4, 0, 0, 0, 0, time.UTC)) != "3d ago" {
		t.Fatal("relative time")
	}
}
func BenchmarkTableV2Render(b *testing.B) {
	cols := make([]Column, 10)
	for i := range cols {
		cols[i] = Column{Key: fmt.Sprintf("c%d", i)}
	}
	rows := make([]json.RawMessage, 5000)
	for i := range rows {
		rows[i] = json.RawMessage(`{"c0":"value","c1":42}`)
	}
	tbl := &Table{Specs: cols, Rows: rows, Width: 100, Height: 20}
	tbl.View()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tbl.View()
	}
}

func TestT47VisibleColumnsMatchesTheHeader(t *testing.T) {
	tb := Table{Specs: []Column{{Key: "a", Title: "Alpha", MinWidth: 10}, {Key: "b", Title: "Beta", MinWidth: 10}, {Key: "c", Title: "Gamma", MinWidth: 10}, {Key: "d", Title: "Delta", MinWidth: 10}},
		Rows: []json.RawMessage{json.RawMessage(`{"a":"1","b":"2","c":"3","d":"4"}`)}}
	for _, w := range []int{0, 14, 26, 40, 60, 120} {
		for off := 0; off < 3; off++ {
			tb.Width, tb.HorizontalOffset = w, off
			header, _, _ := strings.Cut(ansi.Strip(tb.View()), "\n")
			want := 0
			// The old parse also counted the trailing "1/1" position: an overcount.
			if h := strings.TrimSpace(regexp.MustCompile(`\s+\d+/\d+$`).ReplaceAllString(header, "")); h != "" {
				want = len(regexp.MustCompile(`\s{2,}`).Split(h, -1)) // the old header parse
			}
			if got := tb.VisibleColumns(); got != want {
				t.Errorf("width %d offset %d: VisibleColumns %d, header %q shows %d", w, off, got, header, want)
			}
		}
	}
}
