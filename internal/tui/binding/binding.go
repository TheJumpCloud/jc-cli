// Package binding defines the screen-independent action contract.
package binding

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// Binding associates a key with the action advertised in contextual help.
// Higher Priority values appear first in short help. A nil Enabled predicate
// means enabled; a nil Handler means the binding is unavailable.
type Binding struct {
	Key      key.Binding
	Handler  func() tea.Cmd
	Enabled  func() bool
	Group    string
	Priority int
}

// Active reports whether this binding can currently be dispatched.
func (b Binding) Active() bool {
	return b.Handler != nil && b.Key.Enabled() && (b.Enabled == nil || b.Enabled())
}
