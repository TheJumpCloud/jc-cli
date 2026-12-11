package session

import (
	"fmt"
	"sync"
)

// actionProviders holds the supported-action provider per session. A side table
// (not a field) keeps Session's snapshot struct untouched.
// shortcut: entries live as long as the process; a TUI builds a handful of sessions, so no eviction until org switching creates many.
var actionProviders sync.Map

// WithActions installs the supported-action provider (internal/tui/actions.Provider;
// typed any so this package does not import it). nil removes it. Returns s.
func (s *Session) WithActions(p any) *Session {
	if s == nil {
		return nil
	}
	if p == nil {
		actionProviders.Delete(s)
	} else {
		actionProviders.Store(s, p)
	}
	return s
}

// Actions returns the installed provider, or nil: with none, no action is advertised.
func (s *Session) Actions() any {
	if s == nil {
		return nil
	}
	p, _ := actionProviders.Load(s)
	return p
}

// ReviewDetails is Details plus a typed confirmation phrase for every destructive
// class, not only the user/device delete paths Details knows. Confirmation UIs
// must show and require this phrase.
func (p *Plan) ReviewDetails() Details {
	d := p.Details()
	if d.Phrase != "" || d.Class != "destructive" {
		return d
	}
	p.mu.Lock()
	name, n := p.name, len(p.action.Targets)
	p.mu.Unlock()
	switch {
	case n == 0:
	case n == 1 && name != "":
		d.Phrase = name
	case n == 1:
		p.mu.Lock()
		d.Phrase = p.action.Targets[0]
		p.mu.Unlock()
	default:
		d.Phrase = fmt.Sprintf("%s %d targets", d.Verb, n)
	}
	return d
}
