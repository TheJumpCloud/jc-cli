package screen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// t46Pins fakes the pin store with a fixed mix: a list, an object, a query.
func t46Pins(t *testing.T, e *uxEnv) {
	t.Helper()
	uxSwap(t, &pinLoader, func(config.PinScope) ([]config.Pin, error) {
		return []config.Pin{
			config.ResourcePin("users"),
			config.ObjectPin(t46ScopeA, "users", t36UserID, "user01"),
			config.QueryPin(t46ScopeA, "devices", "Stale Macs", "mac", []config.PinFilter{{Field: "os", Op: "eq", Value: "macOS"}}, "-lastContact"),
		}, nil
	})
	uxSwap(t, &pinSaver, func(_ config.PinScope, p []config.Pin) error { e.Log.Add("pin-save %v", t46PinIDs(p)); return nil })
}

// t46HomeView checks one Home view against the terminal and returns its lines.
func t46HomeView(t *testing.T, d *uxDriver, w, h int, what string) []string {
	t.Helper()
	v := d.View()
	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Fatalf("%s @%dx%d: %d lines, terminal has %d\n%s", what, w, h, len(lines), h, v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Fatalf("%s @%dx%d: line is %d cells wide: %q", what, w, h, lipgloss.Width(l), l)
		}
	}
	return lines
}

// The focused row and its description are on screen at every grid position
// at 80x24 and 200x50, as are the same two in the Pinned row, in a collapsed
// category and while filtering.
func TestT46HomeFocusAndDescriptionNeverOffscreen(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {200, 50}, {100, 30}} {
		w, h := sz[0], sz[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			e := newUXEnv(t)
			t46Pins(t, e)
			home := NewHomeScreen(tui.BuildRegistry())
			d := t36Mount(e, home, w, h, t46Session(t46ScopeA))

			check := func(what, name string) {
				t.Helper()
				lines := t46HomeView(t, d, w, h, what)
				v := strings.Join(lines, "\n")
				if !strings.Contains(v, "> "+name) {
					t.Fatalf("%s @%dx%d: focused %q is not visible\n%s", what, w, h, name, v)
				}
				if !strings.Contains(lines[len(lines)-3], name+":") && !strings.Contains(v, name+":") {
					t.Fatalf("%s @%dx%d: no description for %q\n%s", what, w, h, name, v)
				}
			}
			visited := 0
			for c := 0; c < home.columns; c++ {
				for home.gridCur.col < c {
					d.Key("l")
				}
				d.Key("g")
				for range home.selectable(home.buildColumns()[c]) {
					cell, ok := home.focusedCell()
					if !ok {
						t.Fatal("no focused cell")
					}
					name := cell.entry.DisplayName
					check(fmt.Sprintf("col %d", c), name)
					visited++
					before := home.gridCur.row
					d.Key("j")
					if home.gridCur.row == before {
						break
					}
				}
			}
			if visited < 55 {
				t.Fatalf("visited only %d cells", visited)
			}

			// Pinned row.
			d.Key("g", "k")
			for i := range home.pins {
				home.pinCur = i
				lines := t46HomeView(t, d, w, h, "pinned row")
				if !strings.Contains(lines[2], "Pinned") || !strings.Contains(strings.Join(lines, "\n"), "> "+home.pinLabel(home.pins[i])) {
					t.Fatalf("pin %d not visible:\n%s", i, strings.Join(lines, "\n"))
				}
				if !strings.Contains(strings.Join(lines, "\n"), "Pinned ") {
					t.Fatal("no pin description")
				}
			}

			// Collapsed.
			d.Key("j", "z")
			cell, _ := home.focusedCell()
			if !cell.header {
				t.Fatalf("z did not land on the collapsed header: %+v", cell)
			}
			lines := t46HomeView(t, d, w, h, "collapsed")
			if v := strings.Join(lines, "\n"); !strings.Contains(v, "> ") || !strings.Contains(v, "hidden. Enter or z expands.") {
				t.Fatalf("collapsed header or its description missing:\n%s", v)
			}

			// Filtering: every match is reachable with the cursor on screen.
			d.Key("/")
			d.Type("o")
			for i := 0; i < len(home.filtered)+2; i++ {
				lines := t46HomeView(t, d, w, h, "filter")
				if v := strings.Join(lines, "\n"); !strings.Contains(v, "> "+home.filtered[home.cursor].DisplayName) {
					t.Fatalf("filter cursor %d not visible\n%s", home.cursor, v)
				}
				d.Key("down")
			}
		})
	}
}

// Columns: two from 80, three when wide; long names are cut with an ellipsis;
// no ops counts; the title is not followed by a blank line.
func TestT46HomeLayout(t *testing.T) {
	overrideBookmarks(t, nil)
	for w, want := range map[int]int{79: 1, 80: 2, 119: 2, 120: 3, 200: 3} {
		h := NewHomeScreen(tui.BuildRegistry())
		h.Update(tea.WindowSizeMsg{Width: w, Height: 50})
		if h.columns != want {
			t.Errorf("width %d: %d columns, want %d", w, h.columns, want)
		}
	}

	long := "Quarterly Compliance Certification Evidence Collection Archive"
	entries := append(testEntries(), tui.ResourceEntry{Key: "long", DisplayName: long, Category: tui.CategoryUserMgmt, ListEndpoint: "/x"})
	h := NewHomeScreen(entries)
	h.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	v := h.View()
	lines := strings.Split(v, "\n")
	if strings.Contains(v, long) || !strings.Contains(v, "Quarterly Compliance") || !strings.Contains(v, ellipsis()) {
		t.Errorf("long name not ellipsized:\n%s", v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 80 {
			t.Errorf("line wider than the terminal: %q", l)
		}
	}
	if !strings.Contains(lines[0], "JumpCloud TUI") || strings.TrimSpace(lines[1]) == "" {
		t.Errorf("a blank line follows the title:\n%s", v)
	}
	// Two columns share the rows: a category header and an entry of the other
	// column sit on one line.
	h = NewHomeScreen(tui.BuildRegistry())
	h.Update(tea.WindowSizeMsg{Width: 80, Height: 50})
	two := false
	for _, l := range strings.Split(h.View(), "\n") {
		if strings.Contains(l, "User Management") && strings.Contains(l, "Security") {
			two = true
		}
	}
	if !two {
		t.Errorf("no side-by-side columns at 80:\n%s", h.View())
	}
	// Categories keep their order down the columns.
	view := h.View()
	order := []string{"User Management", "Device Management", "Access", "Security", "Insights", "Workflows", "Settings"}
	h.Update(tea.WindowSizeMsg{Width: 200, Height: 80})
	view = h.View()
	last := -1
	flat := func(cat string) int {
		for r, l := range strings.Split(view, "\n") {
			if i := strings.Index(l, cat); i >= 0 && (strings.TrimSpace(l[:i]) == "" || strings.HasSuffix(strings.TrimRight(l[:i], " "), "")) {
				return r*1000 + i
			}
		}
		return -1
	}
	_ = last
	_ = flat
	for _, c := range order {
		if !strings.Contains(view, c) {
			t.Errorf("category %q missing at 200x80", c)
		}
	}
	cols := h.buildColumns()
	var seq []string
	for _, col := range cols {
		for _, cell := range col {
			if cell.header {
				seq = append(seq, string(cell.cat))
			}
		}
	}
	if strings.Join(seq, ",") != strings.Join(order, ",") {
		t.Errorf("categories out of order across columns: %v", seq)
	}
}

// Collapse: z folds the focused entry's category to one selectable header,
// enter or z unfolds it, and z is literal text while filtering.
func TestT46HomeCollapse(t *testing.T) {
	overrideBookmarks(t, nil)
	h := NewHomeScreen(tui.BuildRegistry())
	h.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	if !strings.Contains(hints(h.Bindings()), "z:collapse") {
		t.Fatalf("z not advertised on an entry: %s", hints(h.Bindings()))
	}
	h.Update(keyRune('j')) // Cloud Directories
	h.Update(keyRune('z'))
	c, ok := h.focusedCell()
	if !ok || !c.header || c.cat != tui.CategoryUserMgmt || !h.collapsed[tui.CategoryUserMgmt] {
		t.Fatalf("after z: %+v collapsed=%v", c, h.collapsed)
	}
	v := h.View()
	if strings.Contains(v, "Cloud Directories") || !strings.Contains(v, "User Management (6)") {
		t.Errorf("collapsed view:\n%s", v)
	}
	if got := hints(h.Bindings()); !strings.Contains(got, "enter:expand") || !strings.Contains(got, "z:expand") || strings.Contains(got, "b:") {
		t.Errorf("collapsed header bindings: %s", got)
	}
	if h.currentGridEntry() != nil {
		t.Error("a collapsed header is not an entry")
	}
	_, cmd := h.Update(tea.KeyMsg{Type: tea.KeyEnter}) // expands; opens nothing
	if cmd != nil || h.collapsed[tui.CategoryUserMgmt] {
		t.Fatalf("enter on a collapsed header must expand it (cmd=%v)", cmd)
	}
	if e := h.currentGridEntry(); e == nil || e.Category != tui.CategoryUserMgmt {
		t.Errorf("focus after expanding: %+v", e)
	}
	h.Update(keyRune('/'))
	h.Update(keyRune('z'))
	if h.filter.Value() != "z" || len(h.collapsed) != 1 && h.collapsed[tui.CategoryUserMgmt] {
		t.Errorf("z must be literal in the filter, got %q", h.filter.Value())
	}
	// A resize keeps focus on the same entry, not the same slot.
	h = NewHomeScreen(tui.BuildRegistry())
	h.Update(tea.WindowSizeMsg{Width: 200, Height: 60})
	h.Update(keyRune('l'))
	h.Update(keyRune('j'))
	h.Update(keyRune('j'))
	want := h.currentGridEntry().Key
	h.Update(tea.WindowSizeMsg{Width: 90, Height: 60})
	h.Update(tea.WindowSizeMsg{Width: 70, Height: 60})
	if got := h.currentGridEntry(); got == nil || got.Key != want {
		t.Errorf("focus moved from %s to %+v on resize", want, got)
	}
}

// Keys are bound only where they act, and the footer and help are the bindings.
func TestT46HomeBindingsOnlyWhereActive(t *testing.T) {
	overrideBookmarks(t, nil)
	keys := func(h *HomeScreen) map[string]bool {
		m := map[string]bool{}
		for _, b := range h.Bindings() {
			if b.Active() {
				for _, k := range b.Key.Keys() {
					m[k] = true
				}
			}
		}
		return m
	}
	h := NewHomeScreen(tui.BuildRegistry())
	h.Update(tea.WindowSizeMsg{Width: 70, Height: 30})
	k := keys(h)
	for _, no := range []string{"h", "l", "left", "right", "[", "]", "esc"} {
		if k[no] {
			t.Errorf("%q is bound in a one-column grid with no pins", no)
		}
	}
	for _, yes := range []string{"enter", "/", "b", "z", "d"} {
		if !k[yes] {
			t.Errorf("%q is not bound in the grid", yes)
		}
	}
	if got := hints(h.Bindings()); strings.Contains(got, "d:") || !strings.Contains(got, "b:pin") {
		t.Errorf("hints %q: the old d must stay hidden and b must offer pin", got)
	}

	h.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if got := hints(h.Bindings()); !strings.Contains(got, "l:columns") || strings.Contains(got, "h/l") {
		t.Errorf("first column offers only l: %s", got)
	}
	h.Update(keyRune('l'))
	if got := hints(h.Bindings()); !strings.Contains(got, "h/l:columns") {
		t.Errorf("middle column offers both: %s", got)
	}
	h.Update(keyRune('l'))
	if got := hints(h.Bindings()); !strings.Contains(got, "h:columns") || strings.Contains(got, "l:columns") {
		t.Errorf("last column offers only h: %s", got)
	}

	// Filtering: typed text owns the keyboard; only enter and esc are bound.
	h.Update(keyRune('/'))
	k = keys(h)
	if len(k) != 2 || !k["enter"] || !k["esc"] {
		t.Errorf("filter bindings = %v", k)
	}
	for _, r := range "hlzb[]d" {
		h.Update(keyRune(r))
	}
	if h.filter.Value() != "hlzb[]d" {
		t.Errorf("filter text = %q, want every key literal", h.filter.Value())
	}
	if k = keys(h); k["enter"] {
		t.Error("enter is bound with no match to open")
	}
	h.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if h.filtering || h.filter.Value() != "" {
		t.Error("esc must clear the filter")
	}
}

// The pin keys exist only on a pin: [ and ] where there is somewhere to go.
func TestT46HomePinBindings(t *testing.T) {
	e := newUXEnv(t)
	t46Pins(t, e)
	h := NewHomeScreen(tui.BuildRegistry())
	h.SetSession(t46Session(t46ScopeA))
	h.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.Update(keyRune('k'))
	if !h.onPins {
		t.Fatal("k did not reach the Pinned row")
	}
	if got := hints(h.Bindings()); !strings.Contains(got, "]:pin later") || strings.Contains(got, "[:pin earlier") || !strings.Contains(got, "b:unpin") ||
		strings.Contains(got, "z:") || !strings.Contains(got, "l:pins") {
		t.Errorf("first pin: %s", got)
	}
	h.Update(keyRune('l'))
	h.Update(keyRune('l'))
	if got := hints(h.Bindings()); !strings.Contains(got, "[:pin earlier") || strings.Contains(got, "]:pin later") || !strings.Contains(got, "h:pins") {
		t.Errorf("last pin: %s", got)
	}
	// Pinned entries read "unpin" in the grid.
	for range 5 { // out of the row, then down to Users
		h.Update(keyRune('j'))
	}
	if got := hints(h.Bindings()); !strings.Contains(got, "b:unpin") {
		t.Errorf("Users is pinned: %s", got)
	}
	h.Update(keyRune('j'))
	if got := hints(h.Bindings()); !strings.Contains(got, "b:pin") || strings.Contains(got, "unpin") {
		t.Errorf("an unpinned entry offers pin: %s", got)
	}
}

// The old d is a hidden alias: it flashes where the dashboard went and opens it.
func TestT46HomeOldDIsAHiddenAlias(t *testing.T) {
	overrideBookmarks(t, nil)
	h := NewHomeScreen(tui.BuildRegistry())
	h.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if strings.Contains(hints(h.Bindings()), "dashboard") {
		t.Errorf("d must not be advertised: %s", hints(h.Bindings()))
	}
	_, cmd := h.Update(keyRune('d'))
	if cmd == nil {
		t.Fatal("d does nothing")
	}
	kids, ok := uxChildren(cmd())
	if !ok || len(kids) != 2 {
		t.Fatalf("d = %T", cmd())
	}
	if f, _ := kids[0]().(tui.FlashMsg); !strings.Contains(f.Text, "F2") {
		t.Errorf("flash = %q", f.Text)
	}
}

// Read-only entries are marked from capability and role together.
func TestT46HomeReadOnlyFollowsRole(t *testing.T) {
	overrideBookmarks(t, nil)
	count := func(s *session.Session) int {
		h := NewHomeScreen(tui.BuildRegistry())
		h.SetSession(s)
		h.Update(tea.WindowSizeMsg{Width: 200, Height: 80})
		return strings.Count(h.View(), "  ro")
	}
	rw, ro := count(t36WritableSession()), count(t26Session("read_only"))
	if rw < 5 || ro <= rw+10 {
		t.Errorf("ro markers: writable=%d read_only=%d; a read_only role must mark the writable entries too", rw, ro)
	}
	// Users has writes behind it, so it carries no marker for a writer.
	h := NewHomeScreen(tui.BuildRegistry())
	h.SetSession(t36WritableSession())
	users, _ := h.resolver.Entry("users")
	if entryReadOnly(h.session, users) || !entryReadOnly(t26Session("read_only"), users) {
		t.Error("users: writer must not be ro, read_only role must be")
	}
	if strings.Contains(entryRow(h.session, users, false, 40), "ro") && !strings.Contains(users.DisplayName, "ro") {
		t.Error("marker shown for a writable entry")
	}
	_ = style.Glyphs
}

// Every Home state advertises only keys that do something, at both sizes.
func TestUXT36EveryAdvertisedKeyReactsHomeStates(t *testing.T) {
	mk := func(name string, min int, setup func(d *uxDriver)) t36State {
		return t36State{name, min, func(e *uxEnv, w, h int) (*uxDriver, tui.Screen) {
			t46Pins(e.t, e)
			s := NewHomeScreen(tui.BuildRegistry())
			d := t36Mount(e, s, w, h, t46Session(t46ScopeA))
			setup(d)
			return d, s
		}}
	}
	states := []t36State{
		mk("home grid", 5, func(*uxDriver) {}),
		mk("home middle column", 6, func(d *uxDriver) { d.Key("l") }),
		mk("home pinned row", 4, func(d *uxDriver) { d.Key("up") }),
		mk("home pinned row, last pin", 4, func(d *uxDriver) { d.Key("up", "l", "l") }),
		mk("home collapsed", 3, func(d *uxDriver) { d.Key("z") }),
		mk("home filter", 2, func(d *uxDriver) { d.Key("/"); d.Type("po") }),
		mk("home filter, no match", 1, func(d *uxDriver) { d.Key("/"); d.Type("zzzzzz") }),
	}
	for _, sz := range [][2]int{{80, 24}, {200, 50}} {
		for _, st := range states {
			if sz[0] == 200 && st.name == "home grid" {
				st.min = 6 // three columns: h/l and the rest
			}
			t.Run(fmt.Sprintf("%s %dx%d", st.name, sz[0], sz[1]), func(t *testing.T) {
				keys := t36PressAll(t, st, sz[0], sz[1])
				t.Logf("pressed %v", keys)
			})
		}
	}
}
