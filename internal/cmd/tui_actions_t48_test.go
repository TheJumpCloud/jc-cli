package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

func planView(t *testing.T, s *session.Session, p *session.Plan) string {
	t.Helper()
	c := component.NewConfirm(s, p, func(session.Action) {})
	c.SetSize(120, 30)
	return c.View()
}

func contractNamed(t *testing.T, name string) contract {
	t.Helper()
	for _, c := range contracts() {
		if c.name == name {
			return c
		}
	}
	t.Fatalf("no contract %q", name)
	return contract{}
}

// B2: the commands-run plan names the command AND the device or group it runs
// on, and the real request is untouched (TestTUIActionWireMatchesCLI).
func TestT48CommandsRunPlanShowsTarget(t *testing.T) {
	for _, tc := range []struct{ name, id, label string }{
		{"commands run on device", cD, "JDOE-MBP"},
		{"commands run on group", cG, "Update Agents"}, // the wire server names every object
	} {
		srv, rec := newWireServer(t)
		s := testSession("")
		s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
		c := contractNamed(t, tc.name)
		plan, err := offered(t, s, c).Preview(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		d := plan.Details()
		if len(d.Targets) != 2 || d.Targets[0] != cC || !strings.Contains(d.Targets[1], tc.id) || !strings.Contains(d.Targets[1], tc.label) {
			t.Errorf("%s: Details.Targets = %q", tc.name, d.Targets)
		}
		if d.Count != 1 {
			t.Errorf("%s: Count = %d, want 1 (the second target is display-only)", tc.name, d.Count)
		}
		if d.Phrase != "Update Agents" {
			t.Errorf("%s: typed phrase changed to %q", tc.name, d.Phrase)
		}
		v := planView(t, s, plan)
		for _, want := range []string{cC, tc.id, tc.label} {
			if !strings.Contains(v, want) {
				t.Errorf("%s: plan lacks %q:\n%s", tc.name, want, v)
			}
		}
		if strings.Contains(v, "hidden") {
			t.Errorf("%s: the plan hides the target:\n%s", tc.name, v)
		}
		if w := rec.writes(); len(w) != 0 {
			t.Errorf("%s: preview wrote %v", tc.name, w)
		}
	}
}

// The write still goes to the picked target, and only to it.
func TestT48CommandsRunWritesToPickedTarget(t *testing.T) {
	for _, tc := range []struct {
		target actions.Target
		field  string
	}{{actions.Target{Kind: "device", ID: cD2}, `"systems":["` + cD2 + `"]`}, {actions.Target{Kind: "device_group", ID: cG}, `"systemGroups":["` + cG + `"]`}} {
		srv, rec := newWireServer(t)
		s := testSession("")
		s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
		a := offered(t, s, contract{resource: "commands", ids: []string{cC}, action: "run", target: tc.target})
		plan, err := a.Preview(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Execute(context.Background(), plan); err != nil {
			t.Fatal(err)
		}
		w := rec.writes()
		if len(w) != 1 || !strings.Contains(w[0].Body, tc.field) {
			t.Errorf("%v: writes %+v", tc.target, w)
		}
	}
}

// reset-password is a command word, not a secret.
func TestT48ResetPasswordPlanShowsVerb(t *testing.T) {
	srv, _ := newWireServer(t)
	s := testSession("")
	s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
	plan, err := offered(t, s, contractNamed(t, "users reset-password")).Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := plan.Details()
	if d.Verb != "reset-password" || d.Command != "jc users reset-password" {
		t.Errorf("verb %q command %q", d.Verb, d.Command)
	}
	if v := planView(t, s, plan); !strings.Contains(v, "reset-password (mutating)") || strings.Contains(v, "[redacted]") {
		t.Errorf("plan:\n%s", v)
	}
}

// N6: the unbind phrase names both ends; an unreadable end falls back to its ID.
func TestT48UnbindPhraseNamesBothEnds(t *testing.T) {
	srv, _ := newWireServer(t)
	s := testSession("")
	s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
	plan, err := offered(t, s, contractNamed(t, "graph unbind group from app")).Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// the wire server names every object, so both ends read "Update Agents"/"Slack" by their own fields
	if got, want := plan.Details().Phrase, "unbind Update Agents from Slack"; got != want {
		t.Errorf("phrase %q, want %q", got, want)
	}
	if v := planView(t, s, plan); !strings.Contains(v, "application "+cApp+" (Slack)") {
		t.Errorf("plan lacks the link target by name:\n%s", v)
	}
	// target that cannot be read (the wire server has no such device): its ID is used
	c := contract{resource: "users", ids: []string{cU}, action: "unbind", target: actions.Target{Kind: "device", ID: cG}}
	plan, err = offered(t, s, c).Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := plan.Details().Phrase, "unbind alice from "+cG; got != want {
		t.Errorf("fallback phrase %q, want %q", got, want)
	}
}

// N4: a confirmed action that differs from the previewed one in targets, command
// path or payload is rejected with zero writes. Removing the DeepEqual guard in
// actions.Registry.perform makes this fail.
func TestT48RunRejectsAlteredAction(t *testing.T) {
	for name, alter := range map[string]func(*session.Action){
		"swapped target": func(a *session.Action) { a.Targets = []string{cV} },
		"extra target":   func(a *session.Action) { a.Targets = append(a.Targets, cV) },
		"altered action": func(a *session.Action) { a.Argv = []string{"jc", "users", "unlock"} },
		"altered body":   func(a *session.Action) { a.Plan = []byte(`{"account_locked":false}`) },
	} {
		t.Run(name, func(t *testing.T) {
			srv, rec := newWireServer(t)
			s := testSession("")
			s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
			act := offered(t, s, contract{resource: "users", ids: []string{cU}, action: "lock"})
			plan, err := act.Preview(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var confirmed session.Action
			if err := plan.Execute(s, func(a session.Action) { confirmed = a }); err != nil {
				t.Fatal(err)
			}
			altered := confirmed
			alter(&altered)
			if _, err := act.Run(context.Background(), altered); err == nil {
				t.Fatalf("altered action accepted; writes=%v", rec.writes())
			}
			if w := rec.writes(); len(w) != 0 {
				t.Fatalf("writes after a rejected action: %v", w)
			}
		})
	}
}
