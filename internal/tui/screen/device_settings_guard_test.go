package screen

import (
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func TestDeviceSettingsGuard(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		session               *session.Session
		confirm, edit, cancel bool
		want                  int
	}{
		{name: "missing"},
		{name: "read-only", session: session.New(session.Options{Profile: "reader", Role: "read_only", Lookup: func(string) (string, bool) { return "mutating", true }})},
		{name: "plan", session: workflowTestSession()},
		{name: "cancel", session: workflowTestSession(), cancel: true},
		{name: "edit after plan", session: workflowTestSession(), confirm: true, edit: true},
		{name: "confirmed", session: workflowTestSession(), confirm: true, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var puts [][]byte
			s := loadDeviceSettings(t, startDeviceSettingsSrv(t, &puts).URL)
			s.SetSession(tc.session)
			s.toggleCurrent()
			s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
			if tc.cancel {
				s.Update(tea.KeyMsg{Type: tea.KeyEsc})
			}
			if tc.edit {
				s.rows[0].Value = s.rows[0].Original
			}
			if tc.confirm {
				_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
				if cmd != nil {
					runCmd(t, s, cmd)
				}
			}
			if len(puts) != tc.want {
				t.Fatalf("writes=%d want %d", len(puts), tc.want)
			}
		})
	}
}
