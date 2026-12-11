package component

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func TestT47ConfirmPhase(t *testing.T) {
	var n atomic.Int32
	c := t37Confirm([]string{"jc", "devices", "erase"}, []string{"id1"}, "JDOE", &n)
	if c.Phase() != PhaseTyping {
		t.Fatalf("destructive plan starts in phase %v", c.Phase())
	}
	t37Type(c, "JDOE")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if c.Phase() != PhaseArmed {
		t.Fatalf("phase after the phrase = %v", c.Phase())
	}
	t37Y(c)
	if c.Phase() != PhaseDone || n.Load() != 1 {
		t.Fatalf("phase %v, callbacks %d", c.Phase(), n.Load())
	}
	// A no-phrase plan is armed from the start.
	s := session.New(session.Options{Profile: "p", Lookup: func(string) (string, bool) { return "mutating", true }})
	m := NewConfirm(s, session.NewPlan(s, session.NewAction([]string{"jc", "users", "lock"}, []string{"id1"}, []byte(`{}`)), nil, "alice"), func(session.Action) {})
	if m.Phase() != PhaseArmed {
		t.Fatalf("mutating plan phase = %v", m.Phase())
	}
	m.Invalidate()
	if m.Phase() != PhaseDone {
		t.Fatal("invalidated plan is not done")
	}
}

// Capital Y never confirms, with or without a phrase.
func TestT47CapitalYDoesNotConfirm(t *testing.T) {
	var n atomic.Int32
	c := t37Confirm([]string{"jc", "devices", "erase"}, []string{"id1"}, "JDOE", &n)
	t37Type(c, "JDOE")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Y")})
	if n.Load() != 0 || c.Phase() != PhaseArmed {
		t.Fatalf("Y confirmed an armed destructive plan (callbacks %d)", n.Load())
	}
	s := session.New(session.Options{Profile: "p", Lookup: func(string) (string, bool) { return "mutating", true }})
	m := NewConfirm(s, session.NewPlan(s, session.NewAction([]string{"jc", "users", "lock"}, []string{"id1"}, []byte(`{}`)), nil, "alice"), func(session.Action) { n.Add(1) })
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Y")})
	if n.Load() != 0 || m.Phase() != PhaseArmed {
		t.Fatal("Y confirmed a no-phrase plan")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if n.Load() != 1 {
		t.Fatal("y did not confirm")
	}
}

func TestT47SimpleConfirmHasNoTargetLine(t *testing.T) {
	c := NewSimpleConfirm("Discard changes?", func() {})
	c.SetSize(60, 10)
	v := c.View()
	for _, bad := range []string{"Target:", "Org:", "Count:", "unknown", "local"} {
		if strings.Contains(v, bad) {
			t.Fatalf("simple confirm renders %q:\n%s", bad, v)
		}
	}
	if !strings.Contains(v, "Discard changes?") || !strings.Contains(v, "y: confirm") {
		t.Fatalf("question or decision missing:\n%s", v)
	}
}

// One field's unterminated escape must not eat the trusted text beside it.
func TestT47PlanViewSanitizesPerField(t *testing.T) {
	d := session.Details{Verb: "lock", Class: "mutating", Org: "ProdOrg", Targets: []string{"id\x1b]0;evil"}, Count: 1}
	v := (PlanView{Details: d, Width: 80, Height: 12, Decision: "y: confirm"}).View()
	for _, want := range []string{"Org: ProdOrg", "Count: 1", "y: confirm"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%q", want, v)
		}
	}
	if strings.ContainsRune(v, 0x1b) && strings.Contains(v, "\x1b]") {
		t.Fatalf("escape survived: %q", v)
	}
}
