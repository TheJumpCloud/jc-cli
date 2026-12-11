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

func TestRedactR2AndSchema(t *testing.T) {
	for _, field := range []string{"passphrase", "passcode", "psk", "pwd", "pin", "otp", "auth", "authorization", "totp_seed", "salt", "hash", "recovery", "wpa", "webhookUrl", "command", "payload"} {
		plan := `{"` + field + `":"S3CR3T"}`
		if p := NewAction(nil, nil, []byte(plan)).Preview; strings.Contains(p, "S3CR3T") {
			t.Errorf("%s leaked: %s", field, p)
		}
	}
	plan := `[{"uri":"./WiFi/Password","value":"S3CR3T-oma"},{"key":"Setting","value":"S3CR3T-schema"},{"uri":"safe","value":"visible"},{"configFieldID":"abc","value":"S3CR3T-cfg"},{"url":"https://u:S3CR3T-url@host/x?token=S3CR3T-query&ok=yes"},{"body":"{\"password\":\"S3CR3T-nested\"}"}]`
	p := NewAction(nil, nil, []byte(plan), "*.value").Preview
	if strings.Contains(p, "S3CR3T") {
		t.Fatal(p)
	}
	p = NewAction(nil, nil, []byte(plan), "1.value").Preview
	if strings.Contains(p, "S3CR3T") || !strings.Contains(p, "visible") || !strings.Contains(p, "Setting") {
		t.Fatal(p)
	}
}

func TestRedactR2AdditionalCases(t *testing.T) {
	for _, plan := range []string{
		`{"ssh_public_keys":[{"name":"k","public_key":"ssh-rsa AAAA"}]}`,
		`{"a":{"b":{"Password":"S3CR3T-nested"}}}`,
		`{"name":"WifiPassword","value":"S3CR3T-nv"}`,
		`{"mfa":{"secret":"S3CR3T-mfa"}}`,
		`{"payload":"PD94bWw..."}`,
		`{"password":12345}`,
		`{"args":["--password","S3CR3T-arr"]}`,
		`{"sudoPassword":"S3CR3T-sudo"}`,
	} {
		preview := NewAction(nil, nil, []byte(plan)).Preview
		for _, secret := range []string{"S3CR3T", "ssh-rsa AAAA", "PD94bWw", "12345"} {
			if strings.Contains(preview, secret) {
				t.Fatalf("leaked %q: %s", secret, preview)
			}
		}
	}
}

func TestSanitizeArgv(t *testing.T) {
	args := []string{"jc", "--pw", "S3CR3T", "-p", "S3CR3T", "--passwd=S3CR3T", "--bearer", "S3CR3T", "password=S3CR3T", "https://u:S3CR3T@host/?otp=S3CR3T", "safe"}
	got := strings.Join(SanitizeArgv(args), " ")
	if strings.Contains(got, "S3CR3T") || !strings.Contains(got, "safe") {
		t.Fatal(got)
	}
	if args[2] != "S3CR3T" {
		t.Fatal("mutated argv")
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

func TestSanitizeArgvKeepsCommandWords(t *testing.T) {
	got := strings.Join(SanitizeArgv([]string{"jc", "users", "reset-password", "--password", "S3CR3T", "--password=S3CR3T", "--token", "S3CR3T"}), " ")
	if !strings.Contains(got, "reset-password") || strings.Contains(got, "S3CR3T") {
		t.Fatal(got)
	}
	a := NewAction([]string{"jc", "users", "reset-password"}, []string{"u1"}, []byte(`{"action":"expire password"}`))
	if !strings.Contains(a.Preview, "Command: jc users reset-password\n") {
		t.Fatal(a.Preview)
	}
}

func TestRedactKeepsNonSecretArraysButHidesSecretOnes(t *testing.T) {
	const id1, id2 = "aaa111aaa111aaa111aaa111", "bbb222bbb222bbb222bbb222"
	a := NewAction([]string{"jc", "x"}, nil, []byte(`{"systems":["`+id1+`","`+id2+`"],"nested":{"ids":["`+id1+`"]}}`))
	if !strings.Contains(a.Preview, id1) || !strings.Contains(a.Preview, id2) {
		t.Fatalf("non-secret IDs were hidden: %s", a.Preview)
	}
	for _, body := range []string{
		`{"tokens":["S3CR3T"]}`,
		`{"args":["--password","S3CR3T"]}`,
		`{"args":["--password=S3CR3T"]}`,
		`{"secrets":{"list":["S3CR3T"]}}`,
		`["S3CR3T"]`,
		`{"items":["S3CR3T"]}`, // declared sensitive below
	} {
		a := NewAction([]string{"jc", "x"}, nil, []byte(body), "items.*")
		if strings.Contains(a.Preview, "S3CR3T") {
			t.Errorf("%s leaked: %s", body, a.Preview)
		}
	}
}
