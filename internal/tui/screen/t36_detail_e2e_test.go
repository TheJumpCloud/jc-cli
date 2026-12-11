package screen

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

const t36UserID = "5f1b2c3d4e5f6a7b8c000001"

// t36WritableSession classes delete-like paths destructive and create/update
// mutating, as the real manifest does: a destructive class now needs a typed phrase.
func t36WritableSession() *session.Session {
	return session.New(session.Options{Profile: "ops", Lookup: func(p string) (string, bool) {
		if strings.HasSuffix(p, " create") || strings.HasSuffix(p, " update") {
			return "mutating", true
		}
		return "destructive", true
	}})
}

// t36LoadedDetail mounts a loaded, deletable users detail under the real App
// with a writable session, as `jc tui` would.
func t36LoadedDetail(t *testing.T, w, h int) (*uxEnv, *uxDriver, *DetailScreen) {
	e := newUXEnv(t)
	entry := t26Users(e)
	e.Net.On("DELETE", "/api/systemusers/"+t36UserID, uxJSON(`{}`))
	e.Net.On("GET", "/api/v2/users/"+t36UserID+"/associations", uxArray(uxAssociations(3)))
	e.Net.On("GET", "/api/v2/users/"+t36UserID+"/memberof", uxArray(uxMemberOf(3)))
	d := t26Mount(e, NewListScreen(entry), w, h, t36WritableSession())
	detail := NewDetailScreen(entry, t36UserID, "user01")
	d.Send(tui.PushScreenMsg{Screen: detail})
	d.Settle()
	if detail.data == nil || detail.loading {
		t.Fatal("detail did not load")
	}
	return e, d, detail
}

func TestT36DetailDeleteContract(t *testing.T) {
	t.Run("old d teaches and never writes", func(t *testing.T) {
		e, d, detail := t36LoadedDetail(t, 80, 24)
		d.Key("d")
		d.Settle()
		if detail.Confirming() || strings.Contains(d.View(), `Delete "user01"`) {
			t.Fatalf("d opened a delete prompt:\n%s", d.View())
		}
		if !strings.Contains(d.View(), "Delete moved to D") {
			t.Fatalf("no teaching flash:\n%s", d.View())
		}
		// Even a full typed-name flow cannot be reached from d.
		d.Type("user01")
		d.Key("enter", "y")
		d.Settle()
		if n := t26Writes(e); n != 0 {
			t.Fatalf("d led to %d writes", n)
		}
	})

	t.Run("D, typed name, confirm writes exactly once", func(t *testing.T) {
		e, d, detail := t36LoadedDetail(t, 80, 24)
		d.Key("D")
		if !detail.Confirming() || !strings.Contains(d.View(), `Delete "user01"`) {
			t.Fatalf("D did not open the prompt:\n%s", d.View())
		}
		d.Key("y") // naked y is part of the name, not a confirmation
		d.Settle()
		if n := t26Writes(e); n != 0 {
			t.Fatalf("naked y wrote %d", n)
		}
		d.Key("backspace")
		d.Type("wrong")
		d.Key("enter")
		d.Key("y")
		d.Settle()
		if n := t26Writes(e); n != 0 {
			t.Fatalf("wrong name wrote %d", n)
		}
		d.Key("esc")
		d.Key("D")
		d.Type("user01")
		d.Key("enter")
		if !strings.Contains(d.View(), "y: confirm") {
			t.Fatalf("matching name did not arm the confirmation:\n%s", d.View())
		}
		if n := t26Writes(e); n != 0 {
			t.Fatalf("armed prompt wrote %d before y", n)
		}
		d.Key("y")
		d.Settle()
		if n := t26Writes(e); n != 1 {
			t.Fatalf("confirmed delete wrote %d, want exactly 1; log: %v", n, e.Log.Entries())
		}
		d.Key("y") // a stray second confirmation
		d.Settle()
		if n := t26Writes(e); n != 1 {
			t.Fatalf("repeat key wrote again: %d", n)
		}
	})

	t.Run("D on Associations never deletes", func(t *testing.T) {
		e, d, detail := t36LoadedDetail(t, 80, 24)
		d.Key("tab")
		d.Settle()
		if detail.activeTab != 1 {
			t.Fatal("did not reach Associations")
		}
		if f := t26Foot(d); strings.Contains(f, "D:") {
			t.Fatalf("inert D must not be advertised: %q", f)
		}
		d.Key("D")
		d.Settle()
		if detail.Confirming() || strings.Contains(d.View(), `Delete "user01"`) {
			t.Fatalf("D on Associations opened a delete prompt:\n%s", d.View())
		}
		if !strings.Contains(d.View(), "Remove link arrives in a later update") {
			t.Fatalf("no explanation:\n%s", d.View())
		}
		d.Type("user01")
		d.Key("enter", "y")
		d.Settle()
		if n := t26Writes(e); n != 0 {
			t.Fatalf("D on Associations wrote %d", n)
		}
	})

	t.Run("D before the record loads does nothing", func(t *testing.T) {
		e := newUXEnv(t)
		entry := t26Users(e)
		detail := NewDetailScreen(entry, t36UserID, "user01")
		d := t26Mount(e, NewListScreen(entry), 80, 24, t36WritableSession())
		d.Send(tui.PushScreenMsg{Screen: detail})
		d.Collect() // the fetch result stays held: still loading
		d.Key("D")
		if detail.Confirming() {
			t.Fatal("D opened a prompt on an unloaded record")
		}
		if n := t26Writes(e); n != 0 {
			t.Fatalf("wrote %d", n)
		}
	})
}

// The App no longer inspects detail's private state: tab and mode decide the
// bindings, and the footer and help are built from them.
func TestT36DetailBindingsByTabAndMode(t *testing.T) {
	_, d, detail := t36LoadedDetail(t, 80, 24)
	has := func(key, desc string) bool {
		for _, b := range detail.Bindings() {
			if h := b.Key.Help(); b.Active() && h.Key == key && h.Desc == desc {
				return true
			}
		}
		return false
	}
	if !has("D", "delete") || !has("e", "edit") {
		t.Fatalf("fields tab lacks D/e: %s", detail.HelpKeys())
	}
	d.Key("tab")
	d.Settle()
	if has("D", "delete") || has("D", "remove link") || !has("h/l", "target type") {
		t.Fatalf("associations tab wrong: %s", detail.HelpKeys())
	}
	d.Key("tab")
	d.Key("D")
	if has("D", "delete") || !has("enter", "check name") || !has("esc", "cancel") {
		t.Fatalf("typed-name prompt wrong: %s", detail.HelpKeys())
	}
}
