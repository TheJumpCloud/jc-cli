package screen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	tea "github.com/charmbracelet/bubbletea"
)

// t37Real types like a real terminal: space arrives as KeySpace, not KeyRunes.
func t37Real(d *uxDriver, s string) {
	for _, r := range s {
		if r == ' ' {
			d.Send(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		} else {
			d.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
}

func t37Deletes(e *uxEnv) int {
	n := 0
	for _, l := range e.Log.Entries() {
		if strings.HasPrefix(l, "net DELETE") {
			n++
		}
	}
	return n
}

func t37Flashes(e *uxEnv) []string {
	var f []string
	for _, l := range e.Log.Entries() {
		if strings.HasPrefix(l, "flash") {
			f = append(f, l)
		}
	}
	return f
}

func TestT37TypedDeleteNameWithSpaces(t *testing.T) {
	e := newUXEnv(t)
	t36Routes(e)
	e.Net.On("GET", "/api/systems/dev1", uxJSON(`{"_id":"dev1","displayName":"My Mac Pro","hostname":"h"}`))
	e.Net.On("DELETE", "/api/systems/dev1", uxJSON(`{}`))
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(uxEntry(t, "devices"), "dev1", "My Mac Pro")})
	d.Settle()
	d.Key("D")
	t37Real(d, "My")
	// Tab and arrows while typing must not corrupt the name.
	d.Key("tab", "left", "right", "up", "down")
	t37Real(d, " Mac Pro")
	d.Key("enter")
	if strings.Contains(d.View(), "type name") {
		t.Fatalf("typed name not accepted:\n%s", d.View())
	}
	d.Key("y")
	d.Settle()
	if n := t37Deletes(e); n != 1 {
		t.Fatalf("DELETE count = %d, want exactly 1", n)
	}
}

// t37InFlight starts a delete of user01 and holds its result.
func t37InFlight(t *testing.T, failDelete bool) (*uxEnv, *uxDriver) {
	e := newUXEnv(t)
	if failDelete {
		e.Net.On("DELETE", "/api/systemusers/"+t36UserID, uxStatus(500, `{"message":"boom"}`))
	}
	t36Routes(e)
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 100, 30, t36WritableSession())
	d.Send(tui.PushScreenMsg{Screen: NewDetailScreen(uxEntry(t, "users"), t36UserID, "user01")})
	d.Settle()
	d.Key("D")
	t37Real(d, "user01")
	d.Key("enter", "y")
	d.Collect() // the DELETE went out; its result stays held
	if n := t37Deletes(e); n != 1 {
		t.Fatalf("setup: DELETE count = %d", n)
	}
	return e, d
}

func t37IsProgressFlash(m tea.Msg) bool {
	m, _ = uxUnwrap(m)
	f, ok := m.(tui.FlashMsg)
	return ok && strings.Contains(f.Text, "in progress")
}

func t37OnDetail(d *uxDriver) bool { return strings.Contains(d.View(), "user01") }

func TestT37LeaveRefusedDuringInFlightDelete(t *testing.T) {
	for _, k := range []string{"esc", "q", "ctrl+o", "H", "D"} {
		t.Run(k, func(t *testing.T) {
			e, d := t37InFlight(t, false)
			d.Key(k)
			d.Collect()
			d.Deliver(uxNavOnly) // any pop/replace that slipped through
			d.Deliver(t37IsProgressFlash)
			if d.Quit() {
				t.Fatal("quit during an in-flight delete")
			}
			if !t37OnDetail(d) {
				t.Fatalf("left the detail screen (0 pops expected):\n%s", d.View())
			}
			if len(t37Flashes(e)) == 0 {
				t.Fatalf("no flash explaining the refusal; view:\n%s", d.View())
			}
			// The result still lands: flash, then the screen is gone.
			d.Settle()
			var deleted bool
			for _, f := range t37Flashes(e) {
				deleted = deleted || strings.Contains(f, "Deleted")
			}
			if !deleted {
				t.Fatalf("delete result flash lost: %v", t37Flashes(e))
			}
			if t37Deletes(e) != 1 {
				t.Fatalf("DELETE count = %d", t37Deletes(e))
			}
		})
	}
}

func TestT37EscWorksAfterDeleteResult(t *testing.T) {
	e, d := t37InFlight(t, true)
	d.Key("esc")
	d.Collect()
	d.Deliver(uxNavOnly)
	if !t37OnDetail(d) || d.Quit() {
		t.Fatal("esc left during the in-flight delete")
	}
	d.Settle() // the failed result arrives; the screen stays with its error
	if !t37OnDetail(d) {
		t.Fatalf("failed delete should keep the screen:\n%s", d.View())
	}
	d.Key("esc")
	d.Settle()
	if t37OnDetail(d) {
		t.Fatalf("esc did not leave after the result:\n%s", d.View())
	}
	if t37Deletes(e) != 1 {
		t.Fatalf("DELETE count = %d", t37Deletes(e))
	}
}

func TestT37CtrlCStillQuitsDuringDelete(t *testing.T) {
	_, d := t37InFlight(t, false)
	d.Key("ctrl+c")
	d.Collect()
	if !d.Quit() {
		t.Fatal("ctrl+c must stay a hard quit")
	}
}

// A clean form no longer blocks ctrl+o / H; an edited one does.
func TestT37CleanFormAllowsLeave(t *testing.T) {
	for _, edited := range []bool{false, true} {
		for _, k := range []string{"ctrl+o", "H"} {
			t.Run(fmt.Sprintf("edited=%v/%s", edited, k), func(t *testing.T) {
				e := newUXEnv(t)
				t36Routes(e)
				d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), 100, 30, t36WritableSession())
				form := NewFormScreen(uxEntry(t, "users"), "create", nil)
				d.Send(tui.PushScreenMsg{Screen: form})
				d.Settle()
				if edited {
					d.Type("abc")
				}
				if form.Dirty() != edited {
					t.Fatalf("Dirty() = %v, want %v", form.Dirty(), edited)
				}
				d.Send(tui.PushScreenMsg{Screen: t36Dash{}}) // a browse-mode screen above the form
				d.Settle()
				d.Key(k)
				d.Settle()
				onDash := strings.Contains(d.View(), "dashboard stand-in")
				if edited && !onDash {
					t.Fatalf("%s left an edited form:\n%s", k, d.View())
				}
				if !edited && onDash {
					t.Fatalf("%s blocked by a clean form:\n%s", k, d.View())
				}
			})
		}
	}
}
