package screen

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	tea "github.com/charmbracelet/bubbletea"
)

func t36Footer(d *uxDriver) string { return t26Foot(d) }

// y yanks the ID; c is an unadvertised alias that copies and says where it went.
func TestT36YankAndAlias(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	entry := uxEntry(t, "users")
	d := t36Mount(e, NewListScreen(entry), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, t36UserID, "user01")})
	d.Settle()

	d.Key("y")
	d.Settle()
	if len(e.Clipboard) != 1 || e.Clipboard[0] != t36UserID || !strings.Contains(d.View(), "Copied: "+t36UserID) {
		t.Fatalf("y on detail: clipboard=%v\n%s", e.Clipboard, d.View())
	}
	e.Clipboard = nil
	d.Key("c")
	d.Settle()
	if len(e.Clipboard) != 1 || !strings.Contains(d.View(), "Copy ID moved to y") {
		t.Fatalf("c on detail: clipboard=%v\n%s", e.Clipboard, d.View())
	}
	if strings.Contains(t36Footer(d), "c:") {
		t.Fatalf("the c alias must not be advertised: %q", t36Footer(d))
	}

	// List: same contract, on the selected row.
	e.Clipboard = nil
	l := t36Mount(e, NewListScreen(entry), 100, 30, t36WritableSession())
	l.Key("y")
	l.Settle()
	if len(e.Clipboard) != 1 || !strings.Contains(l.View(), "Copied: ") {
		t.Fatalf("y on list: clipboard=%v", e.Clipboard)
	}
	l.Key("c")
	l.Settle()
	if len(e.Clipboard) != 2 || !strings.Contains(l.View(), "Copy ID moved to y") {
		t.Fatalf("c on list: clipboard=%v\n%s", e.Clipboard, l.View())
	}
}

// A failed copy is an error flash, not a silent success (the old `_ =` ignored it).
func TestT36CopyFailureIsReported(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	uxSwap(t, &clipboardWriteFunc, func(string) error { return errors.New("no clipboard") })
	uxSwap(t, &terminalOutput, func() (io.WriteCloser, error) { return nil, errNoTerminal })
	entry := uxEntry(t, "users")
	d := t36Mount(e, NewListScreen(entry), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, t36UserID, "user01")})
	d.Settle()
	d.Key("y")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Clipboard unavailable") || strings.Contains(v, "Copied: "+t36UserID) {
		t.Fatalf("failed copy reported as success:\n%s", v)
	}
}

func TestT36EventCopyJSONAndAlias(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	d := t36Mount(e, NewHomeScreen(nil), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewEventDetailScreen(testEvent)})
	d.Settle()
	d.Key("y")
	d.Settle()
	if len(e.Clipboard) != 1 || !strings.Contains(e.Clipboard[0], "user_login") || !strings.Contains(d.View(), "Copied event JSON") {
		t.Fatalf("y on an event must copy its JSON: %v\n%s", e.Clipboard, d.View())
	}
	d.Key("c")
	d.Settle()
	if len(e.Clipboard) != 2 || !strings.Contains(d.View(), "Copy JSON moved to y") {
		t.Fatalf("c alias: %v\n%s", e.Clipboard, d.View())
	}
	d.Key("e")
	d.Settle()
	if !strings.Contains(d.View(), "Export moved to ctrl+e") || strings.Contains(d.View(), "[j]son") {
		t.Fatalf("e must only teach, not export:\n%s", d.View())
	}
	d.Key("ctrl+e")
	if !strings.Contains(d.View(), "[j]son") {
		t.Fatalf("ctrl+e did not open export:\n%s", d.View())
	}
}

// Y copies the CLI equivalent of the view; it is hidden where there is none.
func TestT36CopyCLI(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	entry := uxEntry(t, "users")
	l := t36Mount(e, NewListScreen(entry), 120, 30, t36WritableSession())
	l.Key("/")
	l.Type("department=Engineering")
	l.Key("enter")
	l.Settle()
	l.Key("esc") // leave the filter field; the filter stays
	l.Key("Y")
	l.Settle()
	want := "jc users list --filter=department=Engineering --org=ops"
	if len(e.Clipboard) != 1 || e.Clipboard[0] != want {
		t.Fatalf("Y on a filtered list copied %v, want %q", e.Clipboard, want)
	}

	e.Clipboard = nil
	d := t36Mount(e, NewListScreen(entry), 120, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, t36UserID, "user01")})
	d.Settle()
	d.Key("Y")
	d.Settle()
	if len(e.Clipboard) != 1 || e.Clipboard[0] != "jc users get "+t36UserID+" --org=ops" {
		t.Fatalf("Y on a detail copied %v", e.Clipboard)
	}

	// directories has no `get`, so its detail has no CLI equivalent: Y is hidden and inert.
	e.Clipboard = nil
	nx := tui.ResourceEntry{Key: "directories", DisplayName: "Directories", Schema: schema.ResourceSchema{Verbs: []string{"list"}}}
	s := NewDetailScreen(nx, "x", "x")
	s.data = []byte(`{"id":"x"}`)
	if strings.Contains(s.HelpKeys(), "Y:") {
		t.Fatalf("Y advertised for a view with no CLI equivalent: %q", s.HelpKeys())
	}
	m := t36Mount(e, NewHomeScreen(nil), 120, 30, t36WritableSession())
	m.Send(tui.PushScreenMsg{Screen: s})
	m.Settle()
	m.Key("Y")
	m.Settle()
	if len(e.Clipboard) != 0 {
		t.Fatalf("Y copied for an inexpressible view: %v", e.Clipboard)
	}
}

// ctrl+e exports where e used to; e only teaches, so it can never dual-dispatch.
func TestT36ExportChord(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	entry := uxEntry(t, "users")
	d := t36Mount(e, NewListScreen(entry), 100, 30, t36WritableSession())
	d.Key("e")
	d.Settle()
	if !strings.Contains(d.View(), "Export moved to ctrl+e") || strings.Contains(d.View(), "[j]son") {
		t.Fatalf("e on a list must only teach:\n%s", d.View())
	}
	d.Key("ctrl+e")
	if !strings.Contains(d.View(), "[j]son clipboard") {
		t.Fatalf("ctrl+e did not open export:\n%s", d.View())
	}
	d.Key("j")
	d.Settle()
	if len(e.Clipboard) != 1 || !strings.Contains(d.View(), "Copied") {
		t.Fatalf("json export to clipboard: %v\n%s", e.Clipboard, d.View())
	}
}

// E (old edit) still edits, says it moved, and the form opens after the flash.
func TestT36EditAlias(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	entry := uxEntry(t, "users")
	d := t36Mount(e, NewListScreen(entry), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(entry, t36UserID, "user01")})
	d.Settle()
	d.Key("E")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Edit Users") || !strings.Contains(v, "Edit moved to e") {
		t.Fatalf("E should open the edit form and name the new key:\n%s", d.View())
	}
}

// F9: the header shows activity while a list or detail loads, and a read in
// flight must not trap the user.
func TestT36BusyHeaderAndLeave(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	entry := uxEntry(t, "users")
	l := NewListScreen(entry)
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: l})
	d.Collect() // the fetch result stays held: the list is loading
	if !l.Busy() || !strings.Contains(strings.Split(d.View(), "\n")[0], "Loading...") {
		t.Fatalf("header must show activity while the list loads:\n%s", d.View())
	}
	if f := t36Footer(d); !strings.Contains(f, "ctrl+o:back") {
		t.Fatalf("a loading list must still advertise how to leave: %q", f)
	}
	d.Key("ctrl+o")
	d.Settle()
	if !strings.Contains(d.View(), "JumpCloud TUI") {
		t.Fatalf("ctrl+o was blocked by a read in flight:\n%s", d.View())
	}

	d.Send(tui.PushScreenMsg{Screen: l})
	d.Settle()
	if l.Busy() || strings.Contains(strings.Split(d.View(), "\n")[0], "Loading...") {
		t.Fatalf("activity must clear when loading ends:\n%s", d.View())
	}

	// Detail: loading lights the header; a delete in flight blocks leaving.
	det := NewDetailScreen(entry, t36UserID, "user01")
	d.Send(tui.PushScreenMsg{Screen: det})
	d.Collect()
	if !det.Busy() || !strings.Contains(strings.Split(d.View(), "\n")[0], "Loading...") {
		t.Fatalf("detail loading must light the header:\n%s", d.View())
	}
	d.DeliverAll()
	d.Settle()
	if det.Busy() {
		t.Fatal("detail still busy after load")
	}
	d.Key("D")
	d.Type("user01")
	d.Key("enter", "y")
	d.Collect() // the DELETE ran; its result is held, so the delete is in flight
	if !det.Busy() {
		t.Fatal("a delete in flight must be busy")
	}
	d.Key("ctrl+o")
	d.Collect()
	d.Deliver(func(m tea.Msg) bool { inner, _ := uxUnwrap(m); _, ok := inner.(tui.FlashMsg); return ok })
	if strings.Contains(d.View(), "JumpCloud TUI") || !det.deleting {
		t.Fatalf("left a screen with a delete in flight:\n%s", d.View())
	}
	if !strings.Contains(d.View(), "Finish work or save the draft before leaving") {
		t.Fatalf("leaving mid-delete must warn:\n%s", d.View())
	}
}

// Pins: a failed save is an error flash, and the in-memory toggle stays.
func TestT36BookmarkSaveErrorFlash(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	uxSwap(t, &bookmarkSaver, func([]string) error { return errors.New("disk full\x1b[31m") })
	h := NewHomeScreen(tui.BuildRegistry())
	d := t36Mount(e, h, 100, 30, t36WritableSession())
	d.Key("b")
	d.Settle()
	v := d.View()
	if !strings.Contains(v, "Could not save bookmark: disk full") || strings.Contains(v, "Bookmarked") {
		t.Fatalf("save error not surfaced:\n%s", v)
	}
	if strings.Contains(v, "\x1b[31m") {
		t.Fatal("error text must be sanitized")
	}
	if len(h.bookmarks) != 1 {
		t.Fatal("the in-memory bookmark must survive a failed save")
	}
}

// h/l move between Home columns like the arrows, and stay literal while filtering.
func TestT36HomeColumnsHL(t *testing.T) {
	h := NewHomeScreen(tui.BuildRegistry())
	h.Update(tea.WindowSizeMsg{Width: 130, Height: 40})
	if h.columns != 3 {
		t.Fatalf("columns = %d", h.columns)
	}
	h.Update(keyRune('l'))
	if h.gridCur.col != 1 {
		t.Fatalf("l: col = %d", h.gridCur.col)
	}
	h.Update(keyRune('h'))
	if h.gridCur.col != 0 {
		t.Fatalf("h: col = %d", h.gridCur.col)
	}
	h.Update(keyRune('/'))
	h.Update(keyRune('h'))
	h.Update(keyRune('l'))
	if h.filter.Value() != "hl" || h.gridCur.col != 0 {
		t.Fatalf("h/l must be literal in the filter, got %q col %d", h.filter.Value(), h.gridCur.col)
	}
}
