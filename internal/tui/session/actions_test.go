package session

import (
	"strings"
	"testing"
	"unicode"
)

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

func TestDetailsPhraseEveryDestructiveClass(t *testing.T) {
	look := func(p string) (string, bool) {
		return map[string]string{"jc devices erase": "destructive", "jc users reset-mfa": "mutating", "jc users delete": "destructive"}[p], true
	}
	s := New(Options{Profile: "p", Lookup: look})
	mk := func(path []string, targets []string, name string) Details {
		return NewPlan(s, NewAction(path, targets, []byte(`{"a":1}`)), nil, name).Details()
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

// Every destructive CLI path the TUI can plan carries a phrase; mutating ones never do.
func TestDetailsPhrasePerDestructiveAction(t *testing.T) {
	s := New(Options{Profile: "p", Lookup: func(p string) (string, bool) {
		if p == "jc users reset-mfa" || p == "jc users update" {
			return "mutating", true
		}
		return "destructive", true
	}})
	for _, path := range []string{
		"jc devices erase", "jc devices lock", "jc devices restart", "jc devices delete", "jc users lock", "jc users delete",
		"jc graph unbind", "jc commands run", "jc bulk users", "jc bulk devices", "jc bulk user-groups", "jc bulk admins",
	} {
		argv := strings.Fields(path)
		d := NewPlan(s, NewAction(argv, []string{"id1"}, []byte(`{}`)), nil, "Alice  Smith").Details()
		if d.Class != "destructive" || d.Phrase == "" {
			t.Errorf("%s: class %q phrase %q", path, d.Class, d.Phrase)
		}
		many := NewPlan(s, NewAction(argv, []string{"id1", "id2"}, []byte(`{}`)), nil, "").Details()
		if many.Phrase == "" {
			t.Errorf("%s with two targets has no phrase", path)
		}
	}
	for _, path := range []string{"jc users reset-mfa", "jc users update"} {
		if d := NewPlan(s, NewAction(strings.Fields(path), []string{"id1"}, []byte(`{}`)), nil, "alice").Details(); d.Phrase != "" {
			t.Errorf("%s needs no phrase: %q", path, d.Phrase)
		}
	}
	// Whitespace collapses and control characters cannot hide in what must be typed.
	d := NewPlan(s, NewAction([]string{"jc", "devices", "erase"}, []string{"id1"}, []byte(`{}`)), nil, "JDOE\x1b]0;x\a  MBP").Details()
	if strings.ContainsFunc(d.Phrase, unicode.IsControl) || strings.Contains(d.Phrase, "  ") {
		t.Errorf("phrase %q", d.Phrase)
	}
	// A name that is all control characters falls back to the ID, never to no phrase.
	if d := NewPlan(s, NewAction([]string{"jc", "devices", "erase"}, []string{"id1"}, []byte(`{}`)), nil, "\x1b\a").Details(); d.Phrase != "id1" {
		t.Errorf("fallback phrase %q", d.Phrase)
	}
}
