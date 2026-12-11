package screen

import (
	"encoding/json"

	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// DetailObject identifies the object a detail screen is showing. Data is the
// loaded record and must be treated as read-only.
type DetailObject struct {
	ResourceKey string
	ID, Name    string
	Data        json.RawMessage
}

// DetailActionProvider is the extension point for per-object actions (lock,
// reset MFA, bind/unbind, ...). The detail screen asks for the bindings that
// apply to the object it shows and appends them to its own, after its built-in
// keys: a provider cannot shadow D, e, y and the rest. Every returned binding
// must follow the screen contract (plan, then confirm, then Authorize/Consume);
// the screen does not wrap or authorize them. ActionsProvider's binding only
// asks the screen to open its chooser: the screen owns the plan, the typed
// confirmation, the write and the result.
type DetailActionProvider interface {
	DetailBindings(obj DetailObject) []binding.Binding
}

// DetailActions resolves the provider installed for a session. It is nil by
// default, so a detail screen advertises no extra action until `jc tui`
// assembly installs ActionsProvider (detail_actions.go), which offers one "A"
// chooser over the session's supported actions. Tests replace it.
var DetailActions func(*session.Session) DetailActionProvider

// providerBindings are the installed provider's bindings for obj, minus any
// key the built-in bindings already own.
func providerBindings(s *session.Session, obj DetailObject, builtin []binding.Binding) []binding.Binding {
	if DetailActions == nil {
		return nil
	}
	p := DetailActions(s)
	if p == nil {
		return nil
	}
	taken := map[string]bool{}
	for _, b := range builtin {
		for _, k := range b.Key.Keys() {
			taken[k] = true
		}
	}
	var out []binding.Binding
	for _, b := range p.DetailBindings(obj) {
		clash := false
		for _, k := range b.Key.Keys() {
			clash = clash || taken[k]
		}
		if !clash {
			out = append(out, b)
		}
	}
	return out
}
