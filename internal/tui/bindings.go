package tui

import (
	"sort"

	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// BindingProvider exposes the bindings available in a screen's current mode.
type BindingProvider interface {
	Bindings() []binding.Binding
}

// BindingMap projects active actions to the Bubbles help.KeyMap interface.
// Groups are ordered by first appearance; short help is ordered by priority.
type BindingMap []binding.Binding

func (m BindingMap) ShortHelp() []key.Binding {
	active := make([]binding.Binding, 0, len(m))
	for _, b := range m {
		if b.Active() {
			active = append(active, b)
		}
	}
	sort.SliceStable(active, func(i, j int) bool { return active[i].Priority > active[j].Priority })
	keys := make([]key.Binding, 0, len(active))
	for _, b := range active {
		keys = append(keys, b.Key)
	}
	return keys
}

func (m BindingMap) FullHelp() [][]key.Binding {
	var groups [][]key.Binding
	indices := make(map[string]int)
	for _, b := range m {
		if !b.Active() {
			continue
		}
		i, ok := indices[b.Group]
		if !ok {
			i = len(groups)
			indices[b.Group] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], b.Key)
	}
	return groups
}

// Dispatch invokes only the first active binding matching msg. The boolean
// distinguishes a handled action returning nil from an unmatched key.
func (m BindingMap) Dispatch(msg tea.KeyMsg) (tea.Cmd, bool) {
	for _, b := range m {
		if b.Active() && key.Matches(msg, b.Key) {
			return b.Handler(), true
		}
	}
	return nil, false
}
