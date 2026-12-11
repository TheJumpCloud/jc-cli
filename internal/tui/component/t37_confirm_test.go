package component

import (
	"sync/atomic"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// t37Type types like a real terminal: space arrives as KeySpace, not KeyRunes.
func t37Type(c *Confirm, s string) {
	for _, r := range s {
		if r == ' ' {
			c.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		} else {
			c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
}

func t37Confirm(argv []string, targets []string, name string, n *atomic.Int32) *Confirm {
	s := session.New(session.Options{Profile: "p", OrgID: "org", Lookup: func(string) (string, bool) { return "destructive", true }})
	p := session.NewPlan(s, session.NewAction(argv, targets, []byte(`{}`)), nil, name)
	c := NewConfirm(s, p, func(session.Action) { n.Add(1) })
	c.SetSize(80, 24)
	return c
}

func t37Y(c *Confirm) { c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}) }

func TestT37ConfirmPhraseWithRealSpaceFiresOnce(t *testing.T) {
	var n atomic.Int32
	c := t37Confirm([]string{"jc", "bulk", "users"}, []string{"a", "b", "c"}, "", &n)
	t37Type(c, "delete")
	// Navigation keys must not corrupt the typed text.
	for _, k := range []tea.KeyType{tea.KeyTab, tea.KeyShiftTab, tea.KeyLeft, tea.KeyRight, tea.KeyUp, tea.KeyDown} {
		c.Update(tea.KeyMsg{Type: k})
	}
	t37Type(c, " 3 users")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	t37Y(c)
	t37Y(c)
	if n.Load() != 1 {
		t.Fatalf("callbacks = %d, want exactly 1\n%s", n.Load(), c.View())
	}
}

func TestT37ConfirmNameWithSpaces(t *testing.T) {
	var n atomic.Int32
	c := t37Confirm([]string{"jc", "devices", "delete"}, []string{"d1"}, "My Mac Pro", &n)
	t37Type(c, "My Mac Pro")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	t37Y(c)
	if n.Load() != 1 {
		t.Fatalf("callbacks = %d, want 1", n.Load())
	}
}

func TestT37ConfirmWrongPhraseDoesNotFire(t *testing.T) {
	var n atomic.Int32
	c := t37Confirm([]string{"jc", "bulk", "users"}, []string{"a", "b", "c"}, "", &n)
	t37Type(c, "delete3 users") // a missing space must not match
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	t37Y(c)
	if n.Load() != 0 {
		t.Fatalf("callbacks = %d, want 0", n.Load())
	}
}
