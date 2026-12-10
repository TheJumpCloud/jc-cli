package screen

import (
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"
)

func TestWorkflowAuthoringGuard(t *testing.T) {
	for _, tc := range []struct {
		name string
		sess *session.Session
	}{
		{"missing", nil}, {"read-only", session.New(session.Options{Profile: "reader", Role: "read_only", Lookup: func(string) (string, bool) { return "mutating", true }})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := authorScreen(t, authorEmailDSL)
			s.SetSession(tc.sess)
			s.name = "test"
			s.rows[0].Value = "ops@example.com"
			if err := s.applyFills(); err != nil {
				t.Fatal(err)
			}
			s.validate()
			s.stage = wfAuthorStageReview
			_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd != nil || s.stage != wfAuthorStageReview || !strings.Contains(s.err, "blocked") {
				t.Fatalf("not blocked: stage %v err %q", s.stage, s.err)
			}
			if msg := s.createCmd()().(wfAuthorCreatedMsg); msg.err == nil {
				t.Fatal("direct create bypassed guard")
			}
		})
	}
}
