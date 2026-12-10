package session

import (
	"strings"
	"testing"
)

func TestNewActionPreviewRedactedAndSnapshot(t *testing.T) {
	for _, plan := range []string{`{"password":"hunter2","nested":{"apiKey":"hunter2","token":"hunter2"}}`, `--password hunter2`, `"hunter2"`} {
		b := []byte(plan)
		a := NewAction([]string{"jc", "users", "create"}, []string{"user"}, b)
		if strings.Contains(a.Preview, "hunter2") || a.Preview == "" {
			t.Fatalf("unsafe preview: %q", a.Preview)
		}
		b[0] = '!'
		if string(a.Plan) != plan {
			t.Fatal("plan was not copied")
		}
	}
}

func TestPreviewFieldsAndNestedSecrets(t *testing.T) {
	plan := `{"displayName":"Alice","password":"hunter2","nested":{"API_KEY":"secret-value","privateData":"hidden-value","visible":42},"items":[{"accessToken":"nested-token","label":"safe-label"}]}`
	a := NewAction([]string{"jc", "users", "create"}, []string{"alice"}, []byte(plan))
	for _, secret := range []string{"hunter2", "secret-value", "hidden-value", "nested-token"} {
		if strings.Contains(a.Preview, secret) {
			t.Fatalf("secret in preview: %s", a.Preview)
		}
	}
	for _, visible := range []string{"jc users create", "alice", "displayName", "Alice", "visible", "42", "safe-label", "SHA-256"} {
		if !strings.Contains(a.Preview, visible) {
			t.Fatalf("missing %q in preview: %s", visible, a.Preview)
		}
	}
}

func TestEmptyProfileFailsClosed(t *testing.T) {
	s := New(Options{OrgID: "org", Lookup: func(string) (string, bool) { return "mutating", true }})
	err := s.Check(NewAction([]string{"jc", "users", "create"}, []string{"user"}, []byte("plan")))
	if err == nil || !strings.Contains(err.Error(), "no profile") {
		t.Fatalf("unexpected result: %v", err)
	}
}

func TestSessionPolicyAndAuthorization(t *testing.T) {
	lookup := func(p string) (string, bool) {
		m := map[string]string{"jc users list": "read-only", "jc users delete": "destructive"}
		v, ok := m[p]
		return v, ok
	}
	s := New(Options{Profile: "prod", Lookup: lookup, Epoch: 1})
	ro := New(Options{Profile: "readonly", Role: "read_only", Lookup: lookup, Epoch: 2})
	read := Action{Argv: []string{"jc", "users", "list"}}
	write := Action{Argv: []string{"jc", "users", "delete"}, Targets: []string{"id"}, Plan: []byte("plan"), Preview: "delete id"}
	local := Action{Argv: []string{"local", "bookmarks"}}
	if s.Check(read) != nil || ro.Check(read) != nil || ro.Check(local) != nil {
		t.Fatal("safe actions denied")
	}
	if ro.Check(write) == nil || (*Session)(nil).Check(write) == nil || s.Check(Action{Argv: []string{"jc", "unknown"}}) == nil {
		t.Fatal("unsafe action allowed")
	}
	missing := New(Options{Profile: "prod"})
	if missing.Check(write) == nil {
		t.Fatal("missing class allowed")
	}
	token, err := s.Authorize(write)
	if err != nil {
		t.Fatal(err)
	}
	if err = token.Consume(s, write); err != nil {
		t.Fatal(err)
	}
	if token.Consume(s, write) == nil {
		t.Fatal("replay allowed")
	}
	token, _ = s.Authorize(write)
	changed := write
	changed.Targets = []string{"other"}
	if token.Consume(s, changed) == nil {
		t.Fatal("changed target allowed")
	}
	token, _ = s.Authorize(write)
	if token.Consume(New(Options{Profile: "prod", Lookup: lookup, Epoch: 1}), write) == nil {
		t.Fatal("cross-session allowed")
	}
	token, _ = s.Authorize(write)
	changed = write
	changed.Plan = []byte("other")
	if token.Consume(s, changed) == nil {
		t.Fatal("changed plan allowed")
	}
}
