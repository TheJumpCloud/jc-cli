package session

// WithActions installs the supported-action provider (internal/tui/actions.Provider;
// typed any so this package does not import it). nil removes it. Returns s.
func (s *Session) WithActions(p any) *Session {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.actions = p
	s.mu.Unlock()
	return s
}

// Actions returns the installed provider, or nil: with none, no action is advertised.
func (s *Session) Actions() any {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.actions
}
