package tui

import (
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

type sessionScreen struct {
	mockScreen
	session *session.Session
	mounted bool
}

func (s *sessionScreen) SetSession(v *session.Session)       { s.session = v }
func (s *sessionScreen) Mount(FrameScope)                    { s.mounted = s.session != nil }
func (s *sessionScreen) Update(tea.Msg) (tea.Model, tea.Cmd) { return s, nil }

func TestAppSessionAttachedBeforeMount(t *testing.T) {
	sess := session.New(session.Options{Profile: "test"})
	home := &sessionScreen{}
	app := NewApp(home, sess)
	if !home.mounted || home.session != sess {
		t.Fatal("home session not attached before mount")
	}
	next := &sessionScreen{}
	app.Update(PushScreenMsg{Screen: next})
	if !next.mounted || next.session != sess {
		t.Fatal("pushed session not attached before mount")
	}
	replacement := &sessionScreen{}
	app.Update(ReplaceScreenMsg{Screen: replacement})
	if !replacement.mounted || replacement.session != sess {
		t.Fatal("replacement session not attached before mount")
	}
}

func TestAppFlashStaleClear(t *testing.T) {
	app := NewApp(&mockScreen{title: "Home"})
	app.Update(FlashMsg{Text: "A"})
	old := app.flashID
	app.Update(FlashMsg{Text: "B"})
	app.Update(ClearFlashMsg{ID: old})
	if app.statusBar.Flash != "B" {
		t.Fatal("stale timer cleared newer flash")
	}
	app.Update(ClearFlashMsg{ID: app.flashID})
	if app.statusBar.Flash != "" {
		t.Fatal("current timer did not clear flash")
	}
}
