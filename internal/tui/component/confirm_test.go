package component

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestConfirmTypedOnce(t *testing.T) {
	s := session.New(session.Options{Profile: "test", OrgID: "org", Lookup: func(string) (string, bool) { return "destructive", true }})
	a := session.NewAction([]string{"jc", "users", "delete"}, []string{"id-1"}, []byte(`{"password":"hidden-secret"}`))
	p := session.NewPlan(s, a, nil, "Alice")
	calls := 0
	c := NewConfirm(s, p, func(session.Action) { calls++ })
	c.SetSize(80, 24)
	key := func(s string) { c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	key("y")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	key("y")
	if calls != 0 {
		t.Fatal("wrong name executed")
	}
	for range []rune("yy") {
		c.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	key("Alice")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	key("y")
	key("y")
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestConfirmPlanBoundedPlain(t *testing.T) {
	style.SetPlain(true)
	defer style.SetPlain(false)
	d := session.Details{Verb: "delete", Class: "destructive", Org: "org", Targets: []string{"stable-id"}}
	for i := 0; i < 100; i++ {
		d.Diff = append(d.Diff, fmt.Sprintf("field%d: old -> new", i))
	}
	for _, offset := range []int{0, 50, 1000} {
		v := (PlanView{Details: d, Width: 80, Height: 24, Offset: offset, Decision: "y: confirm"}).View()
		if !strings.Contains(v, "stable-id") || !strings.Contains(v, "y: confirm") || !strings.Contains(v, "WARNING") {
			t.Fatal(v)
		}
		if strings.ContainsAny(v, "│─┌┐└┘") || lipgloss.Height(v) > 24 || lipgloss.Width(v) > 80 {
			t.Fatal(v)
		}
	}
}

func TestConfirmInvalidationAndSimple(t *testing.T) {
	calls := 0
	c := NewSimpleConfirm("Discard changes?", func() { calls++ })
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if !c.Confirming() {
		t.Fatal("unrelated key")
	}
	c.Invalidate()
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if calls != 0 {
		t.Fatal(calls)
	}
	c = NewSimpleConfirm("Overwrite?", func() { calls++ })
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if calls != 1 {
		t.Fatal(calls)
	}
}
