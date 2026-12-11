package component

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func pickKey[T any](p *PickList[T], s string) tea.Cmd {
	return p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}
func TestPickListKeysAndSelection(t *testing.T) {
	calls := 0
	p := NewPickList(PickListOptions[string]{ID: func(s string) string { return s }, OnEnter: func(string) tea.Cmd { calls++; return nil }, Actions: []PickListAction[string]{{Name: "hidden", Key: key.NewBinding(key.WithKeys("x")), Enabled: func(string) bool { return false }}}})
	p.Width = 80
	p.Height = 24
	p.SetItems([]string{"a", "jkl", "c"})
	pickKey(p, "j")
	if v, _ := p.Selected(); v != "jkl" {
		t.Fatal(v)
	}
	pickKey(p, "G")
	if v, _ := p.Selected(); v != "c" {
		t.Fatal(v)
	}
	pickKey(p, "g")
	if v, _ := p.Selected(); v != "a" {
		t.Fatal(v)
	}
	pickKey(p, "/")
	pickKey(p, "j")
	pickKey(p, "k")
	if p.Filter() != "jk" {
		t.Fatal(p.Filter())
	}
	if v, _ := p.Selected(); v != "jkl" {
		t.Fatal(v)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if calls != 1 {
		t.Fatal(calls)
	}
	for _, b := range p.Bindings() {
		if key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}, b.Key) {
			t.Fatal("hidden action")
		}
	}
	p.Update(tea.KeyMsg{Type: tea.KeyEsc})
	p.SetItems([]string{"c", "jkl", "a"})
	if v, _ := p.Selected(); v != "jkl" {
		t.Fatal(v)
	}
	p.SetItems(nil)
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p.View()
	if _, ok := p.Selected(); ok {
		t.Fatal("selected empty")
	}
}
func TestPickListGroupedAndBounds(t *testing.T) {
	type policy struct{ ID, Group string }
	p := NewPickList(PickListOptions[policy]{ID: func(x policy) string { return x.ID }, Search: func(x policy) string { return x.ID }, Section: func(x policy) string { return x.Group }, Render: func(x policy) string { return x.ID }})
	p.SetItems([]policy{{"alpha", "A\x1b]0;bad\x07"}, {"beta", "B"}})
	for _, size := range [][2]int{{80, 24}, {8, 4}, {1, 1}} {
		p.Width = size[0]
		p.Height = size[1]
		v := p.View()
		lines := strings.Split(v, "\n")
		if len(lines) > size[1] {
			t.Fatal(v)
		}
		for _, l := range lines {
			if lipgloss.Width(l) > size[0] {
				t.Fatal(l)
			}
		}
		if strings.Contains(v, "\x1b]0;") {
			t.Fatal(v)
		}
	}
	p.Width = 80
	p.Height = 24
	p.View()
	if _, ok := p.RowAt(0, 2); ok {
		t.Fatal("section clickable")
	}
	if v, ok := p.RowAt(0, 3); !ok || v.ID != "alpha" {
		t.Fatal(v, ok)
	}
	pickKey(p, "/")
	pickKey(p, "b")
	if v, ok := p.Selected(); !ok || v.ID != "beta" {
		t.Fatal(v, ok)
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
