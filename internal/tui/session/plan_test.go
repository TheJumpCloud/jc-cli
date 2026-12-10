package session

import (
	"strings"
	"testing"
)

func TestPlanExecutionAndInvalidation(t *testing.T) {
	lookup := func(string) (string, bool) { return "destructive", true }
	s := New(Options{Profile: "p", OrgID: "org", Lookup: lookup})
	other := New(Options{Profile: "p", Lookup: lookup})
	a := NewAction([]string{"jc", "users", "delete"}, []string{"id"}, []byte(`{"foo":"bar"}`))
	calls := 0
	run := func(Action) { calls++ }
	p := NewPlan(s, a, nil, "Alice")
	if p.Details().Phrase != "Alice" {
		t.Fatal(p.Details())
	}
	if p.Execute(other, run) == nil || p.Execute(s, run) == nil || calls != 0 {
		t.Fatal("mismatch/replay wrote")
	}
	p = NewPlan(s, a, nil, "Alice")
	p.Invalidate()
	if p.Execute(s, run) == nil || calls != 0 {
		t.Fatal("invalid plan wrote")
	}
	p = NewPlan(s, a, nil, "Alice")
	if err := p.Execute(s, run); err != nil {
		t.Fatal(err)
	}
	if p.Execute(s, run) == nil || calls != 1 {
		t.Fatal("replay")
	}
}

func TestPlanDiffAndBulk(t *testing.T) {
	s := New(Options{Profile: "p", Lookup: func(string) (string, bool) { return "destructive", true }})
	a := NewAction([]string{"jc", "users", "delete"}, []string{"id1", "id2"}, []byte(`[{"name":"wifi","value":"after"},{"name":"password","value":"secret"}]`))
	d := NewPlan(s, a, []byte(`[{"name":"wifi","value":"before"},{"name":"password","value":"oldsecret"}]`), "").Details()
	joined := strings.Join(d.Diff, "\n")
	if d.Phrase != "delete 2 users" || !strings.Contains(joined, "before") || !strings.Contains(joined, "after") || !strings.Contains(joined, "changed (hidden)") || strings.Contains(joined, "oldsecret") || strings.Contains(joined, `"secret"`) {
		t.Fatal(d.Phrase, joined)
	}
}
