package session

// Class returns the manifest class of a canonical command path ("jc users list").
// It is the same lookup Check uses; callers get no authorization from it.
func (s *Session) Class(path string) (string, bool) {
	if s == nil || s.options.Lookup == nil {
		return "", false
	}
	return s.options.Lookup(path)
}

// Writable reports whether this session may perform tenant writes: it must
// have an attached profile (N9 fails closed) and no restrictive role.
func (s *Session) Writable() bool {
	return s != nil && s.options.Profile != "" && s.options.Role == ""
}
