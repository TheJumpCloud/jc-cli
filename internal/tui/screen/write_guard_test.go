package screen

import (
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// Exercise both independently writable device-settings endpoints against the
// HTTP spy, rather than inferring writes from screen state.
func TestWriteGuardDeviceSettingsSinks(t *testing.T) {
	for _, sink := range []struct {
		name string
		row  func(*DeviceSettingsScreen) int
	}{
		{"sign-in", func(*DeviceSettingsScreen) int { return 0 }},
		{"password-sync", func(s *DeviceSettingsScreen) int { return len(s.rows) - 1 }},
	} {
		for _, scenario := range []struct {
			name string
			want int
		}{
			{"missing session", 0}, {"read only", 0}, {"plan only", 0},
			{"cancel", 0}, {"edit after plan", 0}, {"arbitrary keys", 0},
			{"confirmed", 1}, {"replay", 1},
		} {
			t.Run(sink.name+"/"+scenario.name, func(t *testing.T) {
				var puts [][]byte
				s := loadDeviceSettings(t, startDeviceSettingsSrv(t, &puts).URL)
				var sess *session.Session
				switch scenario.name {
				case "missing session":
				case "read only":
					sess = session.New(session.Options{Profile: "reader", Role: "read_only", Lookup: func(string) (string, bool) { return "mutating", true }})
				default:
					sess = workflowTestSession()
				}
				var consumer session.Consumer = s
				consumer.SetSession(sess)
				s.cursor = sink.row(s)
				s.toggleCurrent()
				if scenario.name == "arbitrary keys" {
					_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
					if cmd != nil {
						runCmd(t, s, cmd)
					}
				} else {
					s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
					if scenario.name == "cancel" {
						s.Update(tea.KeyMsg{Type: tea.KeyEsc})
					}
					if scenario.name == "edit after plan" {
						s.rows[s.cursor].Value = s.rows[s.cursor].Original
					}
					if scenario.name != "plan only" {
						_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
						if cmd != nil {
							runCmd(t, s, cmd)
							if scenario.name == "replay" {
								runCmd(t, s, cmd)
							}
						}
					}
				}
				if len(puts) != scenario.want {
					t.Fatalf("HTTP PUT count = %d, want %d", len(puts), scenario.want)
				}
			})
		}
	}
}
