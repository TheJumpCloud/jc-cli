package screen

import (
	"fmt"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// writeGuard checks a prepared action without implicitly authorizing it.
func writeGuard(s *session.Session, a session.Action) error {
	if err := s.Check(a); err != nil {
		if s == nil {
			return fmt.Errorf("write blocked: %w", err)
		}
		return fmt.Errorf("profile %q blocked write: %w", s.Profile(), err)
	}
	return nil
}
