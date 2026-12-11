package component

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// The phrase the confirm view shows must be exactly the phrase the user can
// type: a hostname with invisible or bidi characters must still arm the confirm.
func TestConfirmPhraseIsWhatTheViewShows(t *testing.T) {
	for _, host := range []string{"host\u202eevil", "ho\u200bst", "\ufeffhost", "A\x1b]52;c;QUJD\x07B", "ho\u2060s\u180et", "line\nbreak", "tab\there"} {
		s := session.New(session.Options{Profile: "test", OrgID: "org", Lookup: func(string) (string, bool) { return "destructive", true }})
		a := session.NewAction([]string{"jc", "devices", "erase"}, []string{"id-1"}, []byte(`{}`))
		p := session.NewPlan(s, a, nil, host)
		phrase := p.Details().Phrase
		if phrase != singleLine(phrase) {
			t.Errorf("%q: phrase %q differs from what the view shows (%q)", host, phrase, singleLine(phrase))
		}
		calls := 0
		c := NewConfirm(s, p, func(session.Action) { calls++ })
		c.SetSize(100, 24)
		shown := singleLine(phrase)
		for _, r := range shown {
			if r == ' ' {
				c.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			} else {
				c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			}
		}
		c.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if c.Phase() != PhaseArmed {
			t.Errorf("%q: typing the shown phrase %q did not arm (phase %v)", host, shown, c.Phase())
		}
		if !strings.Contains(c.View(), "y:confirm") && !strings.Contains(c.View(), "confirm") {
			t.Errorf("%q: armed view lacks a confirm hint", host)
		}
	}
	s := session.New(session.Options{Profile: "test", OrgID: "org", Lookup: func(string) (string, bool) { return "destructive", true }})
	a := session.NewAction([]string{"jc", "devices", "erase"}, []string{"id-1"}, nil)
	if got := session.NewPlan(s, a, nil, "host\u202eevil").Details().Phrase; got != "hostevil" {
		t.Errorf("phrase %q", got)
	}
}
