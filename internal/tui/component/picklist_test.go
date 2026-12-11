package component

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type pol struct{ ID, Group, Name string }

func newPol(actions ...PickListAction[pol]) *PickList[pol] {
	p := NewPickList(PickListOptions[pol]{
		ID: func(x pol) string { return x.ID }, Search: func(x pol) string { return x.Name },
		Section: func(x pol) string { return x.Group }, Render: func(x pol) string { return x.Name },
		Noun: "policies", Actions: actions,
	})
	p.Width, p.Height = 40, 12
	return p
}

func polItems(n int) []pol {
	out := make([]pol, n)
	for i := range out {
		out[i] = pol{fmt.Sprintf("id%03d", i), fmt.Sprintf("Group %d", i/5), fmt.Sprintf("policy %03d", i)}
	}
	return out
}

func pickKey[T any](p *PickList[T], s string) tea.Cmd {
	return p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}
func pickNamed[T any](p *PickList[T], t tea.KeyType) tea.Cmd { return p.Update(tea.KeyMsg{Type: t}) }
func pickType[T any](p *PickList[T], s string) {
	for _, r := range s {
		if r == ' ' {
			p.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		} else {
			pickKey(p, string(r))
		}
	}
}

// closeFilter clears the text, then closes the prompt.
func closeFilter[T any](p *PickList[T]) {
	pickNamed(p, tea.KeyEsc)
	pickNamed(p, tea.KeyEsc)
}
func sel(p *PickList[pol]) string {
	v, ok := p.Selected()
	if !ok {
		return "<none>"
	}
	return v.ID
}

// events runs a returned command and flattens batches into PickList events.
func events(cmd tea.Cmd) []PickListEvent[pol] {
	if cmd == nil {
		return nil
	}
	switch m := cmd().(type) {
	case PickListEvent[pol]:
		return []PickListEvent[pol]{m}
	case tea.BatchMsg:
		var out []PickListEvent[pol]
		for _, c := range m {
			out = append(out, events(c)...)
		}
		return out
	}
	return nil
}

func checkFits(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if v != "" && len(lines) > h {
		t.Fatalf("%dx%d: %d lines:\n%s", w, h, len(lines), v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Fatalf("%dx%d: width %d: %q", w, h, lipgloss.Width(l), l)
		}
	}
}

func TestPickListJKTypedWhileFilteringNavigateWhileBrowsing(t *testing.T) {
	p := newPol()
	p.SetItems([]pol{{"1", "", "a"}, {"2", "", "jkl"}, {"3", "", "c"}})
	pickKey(p, "j")
	if sel(p) != "2" {
		t.Fatal("j should move while browsing", sel(p))
	}
	pickKey(p, "k")
	if sel(p) != "1" {
		t.Fatal("k should move while browsing", sel(p))
	}
	pickKey(p, "/")
	pickKey(p, "j")
	pickKey(p, "k")
	if p.Filter() != "jk" {
		t.Fatalf("j/k are literal text while filtering: %q", p.Filter())
	}
	if sel(p) != "2" {
		t.Fatal(sel(p))
	}
}

func TestPickListArrowsMoveWhileFiltering(t *testing.T) {
	p := newPol()
	p.SetItems(polItems(20))
	pickKey(p, "/")
	pickType(p, "policy 00")
	if sel(p) != "id000" || p.Filter() != "policy 00" {
		t.Fatal(sel(p), p.Filter())
	}
	pickNamed(p, tea.KeyDown)
	pickNamed(p, tea.KeyDown)
	if sel(p) != "id002" || !p.Filtering() || p.Filter() != "policy 00" {
		t.Fatalf("down: sel=%s filtering=%v filter=%q", sel(p), p.Filtering(), p.Filter())
	}
	pickNamed(p, tea.KeyUp)
	if sel(p) != "id001" {
		t.Fatal(sel(p))
	}
	// an arrow past the ends neither panics nor leaves the list
	for i := 0; i < 30; i++ {
		pickNamed(p, tea.KeyDown)
	}
	if sel(p) != "id009" {
		t.Fatal(sel(p))
	}
	// the moved-to row survives finishing the filter and clearing it
	pickNamed(p, tea.KeyEnter)
	pickNamed(p, tea.KeyEsc)
	if sel(p) != "id009" || p.Filter() != "" {
		t.Fatal(sel(p), p.Filter())
	}
}

func TestPickListGoToFirstAndLast(t *testing.T) {
	p := newPol()
	p.SetItems(polItems(12))
	pickKey(p, "G")
	if sel(p) != "id011" {
		t.Fatal(sel(p))
	}
	pickKey(p, "g")
	if sel(p) != "id000" {
		t.Fatal(sel(p))
	}
	pickNamed(p, tea.KeyEnd)
	if sel(p) != "id011" {
		t.Fatal(sel(p))
	}
	pickNamed(p, tea.KeyHome)
	if sel(p) != "id000" {
		t.Fatal(sel(p))
	}
	// while filtering, g and G are text
	pickKey(p, "/")
	pickKey(p, "g")
	pickKey(p, "G")
	if p.Filter() != "gG" {
		t.Fatal(p.Filter())
	}
}

func TestPickListEnterFiresExactlyOnce(t *testing.T) {
	p := newPol()
	p.SetItems(polItems(3))
	pickKey(p, "j")
	evs := events(pickNamed(p, tea.KeyEnter))
	if len(evs) != 1 || evs[0].Kind != PickListEnter || evs[0].Item.ID != "id001" {
		t.Fatalf("%+v", evs)
	}
	// Enter while the filter has focus only closes the filter; the next one chooses.
	pickKey(p, "/")
	if evs := events(pickNamed(p, tea.KeyEnter)); len(evs) != 0 || p.Filtering() {
		t.Fatalf("filter enter: %+v filtering=%v", evs, p.Filtering())
	}
	if evs := events(pickNamed(p, tea.KeyEnter)); len(evs) != 1 {
		t.Fatalf("%+v", evs)
	}
	// Through the binding list the key also matches exactly one binding.
	n := 0
	for _, b := range p.Bindings() {
		if key.Matches(tea.KeyMsg{Type: tea.KeyEnter}, b.Key) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d bindings match enter", n)
	}
}

func TestPickListHiddenActionsAbsent(t *testing.T) {
	x := key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "hidden"))
	e := key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit"))
	p := newPol(
		PickListAction[pol]{Name: "hidden", Key: x, Enabled: func(pol) bool { return false }},
		PickListAction[pol]{Name: "edit", Key: e, Enabled: func(it pol) bool { return it.ID == "id001" }},
	)
	p.SetItems(polItems(3))
	has := func(k string) bool {
		for _, b := range p.Bindings() {
			if key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}, b.Key) {
				return true
			}
		}
		return false
	}
	if has("x") || pickKey(p, "x") != nil {
		t.Fatal("always-disabled action is reachable")
	}
	if has("e") || pickKey(p, "e") != nil {
		t.Fatal("action offered on a row where it is disabled")
	}
	pickKey(p, "j")
	if !has("e") {
		t.Fatal("enabled action not offered")
	}
	evs := events(pickKey(p, "e"))
	if len(evs) != 1 || evs[0].Kind != PickListActionEvent || evs[0].Name != "edit" || evs[0].Item.ID != "id001" {
		t.Fatalf("%+v", evs)
	}
	// a disabled key binding is not an action either
	e.SetEnabled(false)
	p.Options.Actions[1].Key = e
	if has("e") {
		t.Fatal("key-disabled action offered")
	}
	// action keys are text while filtering
	p.Options.Actions[1].Key.SetEnabled(true)
	pickKey(p, "/")
	for _, ev := range events(pickKey(p, "e")) {
		if ev.Kind != PickListFilterChanged || p.Filter() != "e" {
			t.Fatalf("action fired while typing: %+v filter=%q", ev, p.Filter())
		}
	}
}

func TestPickListEmptyAndDeletingTheLastRow(t *testing.T) {
	p := newPol()
	p.View()
	for _, k := range []string{"j", "k", "g", "G", "/", "x"} {
		pickKey(p, k)
	}
	pickNamed(p, tea.KeyEnter)
	pickNamed(p, tea.KeyEsc)
	pickNamed(p, tea.KeyEsc)
	p.View()
	if _, ok := p.Selected(); ok {
		t.Fatal("selection in an empty list")
	}
	if p.Select("id000") {
		t.Fatal("Select in an empty list")
	}
	items := polItems(3)
	p.SetItems(items)
	pickKey(p, "G")
	p.SetItems(items[:2]) // the selected last row is gone
	if sel(p) != "id001" {
		t.Fatalf("cursor should land on the new last row: %s", sel(p))
	}
	// and its removal is not remembered: after one more delete it follows the row it landed on
	p.SetItems(items[:1])
	if sel(p) != "id000" {
		t.Fatal(sel(p))
	}
	p.SetItems(nil)
	p.View()
	if evs := events(pickNamed(p, tea.KeyEnter)); len(evs) != 0 {
		t.Fatal("enter in an empty list fired", evs)
	}
	p.SetItems(items) // repopulate from empty
	if sel(p) == "<none>" {
		t.Fatal("no selection after repopulating")
	}
}

func TestPickListSetItemsRestoresByID(t *testing.T) {
	p := newPol()
	items := polItems(10)
	p.SetItems(items)
	pickKey(p, "j")
	pickKey(p, "j")
	pickKey(p, "j")
	if sel(p) != "id003" {
		t.Fatal(sel(p))
	}
	rev := append([]pol(nil), items...)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	p.SetItems(rev)
	if sel(p) != "id003" {
		t.Fatalf("selection should follow the ID when order changes: %s", sel(p))
	}
	p.SetItems(append([]pol{{"new", "Group 0", "new"}}, rev...))
	if sel(p) != "id003" {
		t.Fatal(sel(p))
	}
	// an ID-less snapshot is a different list; the cursor position stays clamped
	p.SetItems(items[:2])
	if v, ok := p.Selected(); !ok || v.ID == "" {
		t.Fatal(v, ok)
	}
}

func TestPickListFilterClearRestoresHiddenSelection(t *testing.T) {
	p := newPol()
	p.SetItems(polItems(20))
	pickKey(p, "G")
	pickKey(p, "/")
	pickType(p, "zzz")
	if sel(p) != "<none>" || !strings.Contains(p.View(), "zzz") {
		t.Fatalf("no-match state: %s\n%s", sel(p), p.View())
	}
	pickNamed(p, tea.KeyEsc) // clear the text
	if sel(p) != "id019" {
		t.Fatalf("clearing the filter should restore the hidden selection: %s", sel(p))
	}
	pickNamed(p, tea.KeyEsc)

	// hidden by a filter that still matches other rows, then restored
	pickKey(p, "g")
	pickKey(p, "j")
	pickKey(p, "j")
	pickKey(p, "/")
	pickType(p, "policy 01")
	if sel(p) == "id002" || sel(p) == "<none>" {
		t.Fatal("filter should have hidden the selection and left another row", sel(p))
	}
	closeFilter(p)
	if sel(p) != "id002" {
		t.Fatalf("restore after a filter that left other rows: %s", sel(p))
	}

	// backspacing the text out brings it back too
	pickKey(p, "/")
	pickType(p, "policy 01")
	for i := 0; i < 2; i++ {
		pickNamed(p, tea.KeyBackspace)
	}
	if sel(p) != "id002" {
		t.Fatal(sel(p))
	}
	pickNamed(p, tea.KeyEsc)
	pickNamed(p, tea.KeyEsc)

	// a move made inside the filter is a new choice and is kept
	pickKey(p, "/")
	pickType(p, "policy 01")
	pickNamed(p, tea.KeyDown)
	moved := sel(p)
	closeFilter(p)
	if sel(p) != moved || moved == "id002" {
		t.Fatalf("moved %s, after clear %s", moved, sel(p))
	}

	// the hidden row is deleted while the filter hides it: no stale restore
	pickKey(p, "g")
	pickKey(p, "/")
	pickType(p, "policy 01")
	p.SetItems(polItems(20)[1:])
	closeFilter(p)
	if sel(p) == "<none>" || sel(p) == "id000" {
		t.Fatal(sel(p))
	}
}

func TestPickListSelect(t *testing.T) {
	p := newPol()
	p.SetItems(polItems(20))
	if !p.Select("id012") || sel(p) != "id012" {
		t.Fatal(sel(p))
	}
	if p.Select("nope") || p.Select("") || sel(p) != "id012" {
		t.Fatal("unknown ID moved the cursor")
	}
	if !strings.Contains(p.View(), "policy 012") {
		t.Fatal("selected row is not scrolled into view")
	}
	// hidden by the filter: false, nothing moves, and clearing restores nothing new
	pickKey(p, "/")
	pickType(p, "policy 00")
	before := sel(p)
	if p.Select("id015") || sel(p) != before {
		t.Fatal("Select reached a filtered-out row")
	}
	if !p.Select("id003") || sel(p) != "id003" {
		t.Fatal(sel(p))
	}
	closeFilter(p)
	if sel(p) != "id003" {
		t.Fatal(sel(p))
	}
	// section headings are never selectable by ID
	if p.Select("Group 0") {
		t.Fatal("selected a heading")
	}
}

func TestPickListSmallHeights(t *testing.T) {
	p := newPol()
	p.SetItems(polItems(5))
	pickKey(p, "G")
	for _, c := range []struct {
		h      int
		filter bool
		shown  bool
	}{{1, false, true}, {2, false, true}, {3, false, true}, {2, true, true}, {3, true, true}, {1, true, false}} {
		p.Width, p.Height = 30, c.h
		closeFilter(p)
		if c.filter {
			pickKey(p, "/")
			pickType(p, "policy")
		}
		pickNamed(p, tea.KeyEnter) // closes the filter when open
		v := p.View()
		checkFits(t, v, 30, c.h)
		if c.shown != strings.Contains(v, "policy 004") {
			t.Fatalf("h=%d filter=%v: focused row visible=%v, want %v:\n%s", c.h, c.filter, !c.shown, c.shown, v)
		}
		evs := events(pickNamed(p, tea.KeyEnter))
		if c.shown && len(evs) != 1 {
			t.Fatalf("h=%d: enter on a shown row should fire once: %+v", c.h, evs)
		}
		if !c.shown && len(evs) != 0 {
			t.Fatalf("h=%d filter=%v: enter selected an invisible row: %+v", c.h, c.filter, evs)
		}
		for _, b := range p.Bindings() {
			if !c.shown && b.Key.Help().Desc == "select" {
				t.Fatalf("h=%d: select advertised with no visible row", c.h)
			}
		}
		if c.shown {
			for y, l := range strings.Split(v, "\n") {
				if strings.Contains(l, "policy 004") {
					if it, ok := p.RowAt(0, y); !ok || it.ID != "id004" {
						t.Fatalf("h=%d RowAt(0,%d): %v %v", c.h, y, it, ok)
					}
				}
			}
		}
	}
	// the focused row follows the cursor at height 2
	p.input.SetValue("")
	p.input.Blur()
	p.rebuild()
	p.Height = 2
	pickKey(p, "k")
	if v := p.View(); !strings.Contains(v, "policy 003") || strings.Contains(v, "policy 004") {
		t.Fatal(v)
	}
}

func TestPickListGroupedSections(t *testing.T) {
	p := newPol()
	p.SetItems([]pol{{"a", "Alpha\x1b]0;bad\x07", "one"}, {"b", "Alpha\x1b]0;bad\x07", "two"}, {"c", "Beta", "three"}})
	v := p.View()
	if strings.Contains(v, "\x1b]0;") {
		t.Fatal(v)
	}
	if strings.Count(v, "Alpha") != 1 || !strings.Contains(v, "Beta") {
		t.Fatalf("one heading per run:\n%s", v)
	}
	if sel(p) != "a" {
		t.Fatalf("cursor starts on a row, not a heading: %s", sel(p))
	}
	pickKey(p, "j")
	pickKey(p, "j") // crosses the Beta heading
	if sel(p) != "c" {
		t.Fatal(sel(p))
	}
	pickKey(p, "k")
	pickKey(p, "k")
	pickKey(p, "k")
	if sel(p) != "a" {
		t.Fatal(sel(p))
	}
	pickKey(p, "G")
	if sel(p) != "c" {
		t.Fatal(sel(p))
	}
	// headings are not clickable; rows are
	lines := strings.Split(p.View(), "\n")
	for y, l := range lines {
		it, ok := p.RowAt(0, y)
		switch {
		case strings.Contains(l, "Alpha") || strings.Contains(l, "Beta"):
			if ok {
				t.Fatalf("heading line %d clickable", y)
			}
		case ok && !strings.Contains(l, it.Name):
			t.Fatalf("RowAt(0,%d)=%s but line is %q", y, it.Name, l)
		}
	}
	// a filter keeps only the headings that still have rows
	pickKey(p, "/")
	pickType(p, "three")
	if v := p.View(); strings.Contains(v, "Alpha") || !strings.Contains(v, "Beta") {
		t.Fatal(v)
	}
}

func TestPickListSizes(t *testing.T) {
	p := newPol()
	p.SetItems(append(polItems(3), pol{"cjk", "グループ", "日本語のポリシー名前"}, pol{"emo", "グループ", "Ünïcødé 👍🏽 policy"}))
	sizes := [][2]int{{80, 24}, {40, 10}, {20, 6}, {8, 4}, {1, 1}}
	for h := 0; h <= 6; h++ {
		for w := 0; w <= 12; w++ {
			sizes = append(sizes, [2]int{w, h})
		}
	}
	for _, filter := range []bool{false, true} {
		if filter {
			pickKey(p, "/")
			pickType(p, "p")
		}
		for _, s := range sizes {
			p.Width, p.Height = s[0], s[1]
			v := p.View()
			if s[0] <= 0 || s[1] <= 0 {
				if v != "" {
					t.Fatalf("%dx%d should be empty: %q", s[0], s[1], v)
				}
				continue
			}
			checkFits(t, v, s[0], s[1])
		}
	}
	// 80x24: heading, rows and the position all fit; the focused row is drawn
	p = newPol()
	p.Width, p.Height = 80, 24
	p.SetItems(polItems(500))
	for _, k := range []string{"G", "g", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "k"} {
		pickKey(p, k)
		v := p.View()
		checkFits(t, v, 80, 24)
		if s, _ := p.Selected(); !strings.Contains(v, s.Name) {
			t.Fatalf("after %q focused %q is off screen:\n%s", k, s.Name, v)
		}
	}
	// narrow: one column of text still shows the focused row
	p.Width, p.Height = 12, 8
	v := p.View()
	checkFits(t, v, 12, 8)
	if s, _ := p.Selected(); !strings.Contains(v, s.Name[:6]) {
		t.Fatal(v)
	}
}

func TestPickListNoColorASCII(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JC_TUI_ASCII", "1")
	style.SetASCII(true)
	t.Cleanup(func() { style.SetASCII(false) })
	p := newPol()
	p.SetItems(append(polItems(4), pol{"u", "Uni", "日本語 👍"}))
	for _, h := range []int{1, 2, 3, 12} {
		for _, filter := range []bool{false, true} {
			p.Width, p.Height = 24, h
			if filter {
				pickKey(p, "/")
			}
			v := p.View()
			checkFits(t, v, 24, h)
			if strings.Contains(v, "\x1b[") {
				t.Fatalf("colour escape under NO_COLOR: %q", v)
			}
			for _, r := range v {
				if r > 0x7e && r != '\n' && r != 0xa0 && r != '─' && // table header rule, owned by Table
					!strings.ContainsRune("日本語👍", r) {
					t.Fatalf("non-ASCII glyph %q in %q", r, v)
				}
			}
			if filter {
				closeFilter(p)
			}
		}
	}
	pickKey(p, "G")
	if v := p.View(); !strings.Contains(v, ">") {
		t.Fatalf("ASCII selection marker missing:\n%s", v)
	}
}

func BenchmarkPickList5k(b *testing.B) {
	p := NewPickList(PickListOptions[string]{ID: func(s string) string { return s }})
	p.Width = 80
	p.Height = 24
	items := make([]string, 5000)
	for i := range items {
		items[i] = fmt.Sprint(i)
	}
	p.SetItems(items)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.View()
	}
}
