package session

import "testing"

func TestActionsSetterGetter(t *testing.T) {
	s := New(Options{Profile: "p"})
	if s.Actions() != nil {
		t.Fatal("provider present by default")
	}
	if s.WithActions("x") != s || s.Actions() != "x" {
		t.Fatal("not installed")
	}
	if New(Options{}).Actions() != nil {
		t.Fatal("providers leaked across sessions")
	}
	s.WithActions(nil)
	if s.Actions() != nil {
		t.Fatal("not removed")
	}
	var nilS *Session
	if nilS.WithActions("x") != nil || nilS.Actions() != nil {
		t.Fatal("nil session")
	}
}

func TestReviewDetailsPhrase(t *testing.T) {
	look := func(p string) (string, bool) {
		return map[string]string{"jc devices erase": "destructive", "jc users reset-mfa": "mutating", "jc users delete": "destructive"}[p], true
	}
	s := New(Options{Profile: "p", Lookup: look})
	mk := func(path []string, targets []string, name string) Details {
		return NewPlan(s, NewAction(path, targets, []byte(`{"a":1}`)), nil, name).ReviewDetails()
	}
	if d := mk([]string{"jc", "devices", "erase"}, []string{"id1"}, "JDOE-MBP"); d.Phrase != "JDOE-MBP" {
		t.Fatalf("%+v", d)
	}
	if d := mk([]string{"jc", "devices", "erase"}, []string{"id1"}, ""); d.Phrase != "id1" {
		t.Fatalf("%+v", d)
	}
	if d := mk([]string{"jc", "devices", "erase"}, []string{"a", "b"}, ""); d.Phrase != "erase 2 targets" {
		t.Fatalf("%+v", d)
	}
	if d := mk([]string{"jc", "users", "reset-mfa"}, []string{"id1"}, "bob"); d.Phrase != "" {
		t.Fatalf("mutating must not need a phrase: %+v", d)
	}
	if d := mk([]string{"jc", "users", "delete"}, []string{"a", "b", "c"}, ""); d.Phrase != "delete 3 users" {
		t.Fatalf("existing delete phrase must win: %+v", d)
	}
}
