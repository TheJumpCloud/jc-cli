package screen

import (
	"encoding/json"
	"regexp"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// The detail screen's action sinks (T-4.7): a chooser action through a real
// actions.Registry, and remove-link on the Associations tab. Each goes through
// the shared matrix like every other write sink.

func guardActionSinks() []guardSink {
	return []guardSink{
		{"detail action destructive (typed)", func(t *testing.T) *guardRig { return guardActionRig(t, "Lock account", false) }},
		{"detail action mutating", func(t *testing.T) *guardRig { return guardActionRig(t, "Reset MFA", false) }},
		{"detail remove link (typed)", func(t *testing.T) *guardRig { return guardActionRig(t, "", true) }},
	}
}

var guardPhraseRe = regexp.MustCompile(`Type (.+?) then enter`)

func guardActionRig(t *testing.T, label string, link bool) *guardRig {
	spy := newGuardSpy(t)
	uxSwap(t, &DetailActions, ActionsProvider)
	entry := tui.RegistryByKey()["users"]
	d := NewDetailScreen(entry, t36UserID, "alice")
	d.SetFetcher(spy.fetcher())
	d.data = json.RawMessage(`{"username":"alice"}`)
	d.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	r := screenRig(d, spy, 1, nil)
	r.setSession = func(s *session.Session) {
		if s != nil && s.Writable() {
			// The shared "good" session classes everything mutating; the real
			// manifest classes lock and unbind destructive.
			s = session.New(session.Options{Profile: "test", Lookup: t47Class})
		}
		if s != nil {
			s.WithActions(actions.New(s, actions.Clients{V1: spy.v1, V2: spy.v2}, t47Ops()))
		}
		d.SetSession(s)
	}
	if link {
		r.arm = func() {
			d.activeTab = 1
			for i, tg := range d.assocTargets {
				if tg == "application" {
					d.assocTargetIdx = i
				}
			}
			d.assocTable.Rows = []json.RawMessage{json.RawMessage(`{"id":"2b2b2b2b2b2b2b2b2b2b2b2b","type":"application","name":"Slack"}`)}
		}
		r.plan = func() { drive(d, guardFire(d, "D")) }
	} else {
		r.plan = func() {
			drive(d, guardFire(d, "A"))
			for i := 0; i < 8 && t47Focus(d.View()) != "" && !guardContains(t47Focus(d.View()), label); i++ {
				guardFire(d, "j")
			}
			drive(d, guardFire(d, "enter"))
		}
	}
	// Re-pointing the screen at another object after review must not redirect the write.
	r.edit = func() { d.id = "other-object" }
	r.cancel = func() { guardFire(d, "esc") }
	r.confirm = func() tea.Cmd {
		if d.confirming {
			if m := guardPhraseRe.FindStringSubmatch(d.View()); m != nil {
				for _, k := range m[1] {
					guardFire(d, string(k))
				}
				guardFire(d, "enter")
			}
		}
		return guardFire(d, "y")
	}
	return r
}

func guardContains(s, sub string) bool {
	return len(sub) > 0 && regexp.MustCompile(regexp.QuoteMeta(sub)).MatchString(s)
}
