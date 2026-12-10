package tui

import "github.com/TheJumpCloud/jc-cli/internal/tui/session"

// AttachSession supplies session services to consumers before they are initialized.
func AttachSession(screen Screen, s *session.Session) {
	if consumer, ok := screen.(session.Consumer); ok {
		consumer.SetSession(s)
	}
}
