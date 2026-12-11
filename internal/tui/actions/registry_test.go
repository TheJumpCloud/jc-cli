package actions

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

const id1 = "aaa111aaa111aaa111aaa111"
const id2 = "bbb222bbb222bbb222bbb222"

type rec struct {
	mu   sync.Mutex
	reqs []string
}

func (r *rec) add(s string) { r.mu.Lock(); r.reqs = append(r.reqs, s); r.mu.Unlock() }
func (r *rec) writes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, s := range r.reqs {
		if !strings.HasPrefix(s, "GET ") {
			out = append(out, s)
		}
	}
	return out
}

func fixture(t *testing.T, role string) (*Registry, *session.Session, *rec) {
	t.Helper()
	r := &rec{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		r.add(q.Method + " " + q.URL.Path + " " + string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"username":"alice"}`))
	}))
	t.Cleanup(ts.Close)
	s := session.New(session.Options{Profile: "p", Role: role, Lookup: func(p string) (string, bool) {
		c, ok := map[string]string{"jc users lock": "destructive", "jc users reset-mfa": "mutating", "jc users list": "read-only"}[p]
		return c, ok
	}})
	clients := Clients{V1: func() (*api.V1Client, error) {
		c := api.NewV1ClientWithKey("k")
		c.BaseURL = ts.URL
		return c, nil
	}}
	step := func(ctx context.Context, rd Reader, p Params) (Built, error) {
		if _, err := rd.Read(ctx, V1, "/systemusers/"+p.IDs[0]); err != nil {
			return Built{}, err
		}
		b := Built{Name: "alice", After: map[string]any{"account_locked": true}}
		for _, id := range p.IDs {
			b.Steps = append(b.Steps, Step{ID: id, Req: Request{API: V1, Call: Update, Path: "/systemusers/" + id, Body: map[string]any{"account_locked": true}}})
		}
		return b, nil
	}
	ops := []Op{
		{Name: "lock", Label: "Lock", Path: []string{"jc", "users", "lock"}, Resources: []string{"users"}, Multi: true, Build: step},
		{Name: "reset-mfa", Label: "Reset MFA", Path: []string{"jc", "users", "reset-mfa"}, Resources: []string{"users"}, Done: StatusAccepted, Build: step},
		{Name: "list", Label: "bogus read", Path: []string{"jc", "users", "list"}, Resources: []string{"users"}, Build: step},
		{Name: "ghost", Label: "unclassified", Path: []string{"jc", "users", "ghost"}, Resources: []string{"users"}, Build: step},
	}
	reg := New(s, clients, ops)
	s.WithActions(reg)
	return reg, s, r
}

func find(t *testing.T, as []Action, name string) Action {
	t.Helper()
	for _, a := range as {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("action %q not offered: %+v", name, as)
	return Action{}
}

func TestNoProviderNoActions(t *testing.T) {
	s := session.New(session.Options{Profile: "p"})
	if For(s, "users", []string{id1}) != nil || Of(s) != nil || For(nil, "users", []string{id1}) != nil {
		t.Fatal("actions advertised without a provider")
	}
	var nilReg *Registry
	if nilReg.For("users", []string{id1}) != nil {
		t.Fatal("nil registry offered actions")
	}
}

func TestOffersOnlyClassifiedWrites(t *testing.T) {
	reg, _, _ := fixture(t, "")
	as := reg.For("users", []string{id1})
	if len(as) != 2 {
		t.Fatalf("want lock and reset-mfa only (read-only and unclassified excluded), got %d", len(as))
	}
	if a := find(t, as, "lock"); a.Class != "destructive" || !a.Destructive {
		t.Fatalf("class %q", a.Class)
	}
	if a := find(t, as, "reset-mfa"); a.Class != "mutating" || a.Destructive {
		t.Fatalf("class %q", a.Class)
	}
	if reg.For("devices", []string{id1}) != nil || reg.For("users", nil) != nil {
		t.Fatal("unknown resource or no IDs must offer nothing")
	}
	if reg.For("users", []string{id1, "../etc"}) != nil {
		t.Fatal("an invalid ID must invalidate the selection")
	}
	if got := reg.For("users", []string{id1, id2}); len(got) != 1 || got[0].Name != "lock" {
		t.Fatalf("single-ID op offered for two IDs: %+v", got)
	}
}

func TestReadOnlyOffersNoWrites(t *testing.T) {
	reg, s, r := fixture(t, "read_only")
	if reg.For("users", []string{id1}) != nil || For(s, "users", []string{id1}) != nil {
		t.Fatal("read_only session was offered writes")
	}
	// Even a caller that bypasses For gets neither a plan nor a write.
	if _, err := reg.preview(context.Background(), reg.ops[0], Params{Resource: "users", IDs: []string{id1}}); err == nil {
		t.Fatal("read_only session produced a plan")
	}
	if len(r.reqs) != 0 {
		t.Fatalf("requests sent: %v", r.reqs)
	}
}

func TestPreviewNeverWrites(t *testing.T) {
	reg, _, r := fixture(t, "")
	plan, err := find(t, reg.For("users", []string{id1, id2}), "lock").Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.writes()) != 0 || len(r.reqs) == 0 {
		t.Fatalf("preview must read and never write: %v", r.reqs)
	}
	d := plan.ReviewDetails()
	if d.Class != "destructive" || d.Phrase != "lock 2 targets" || len(d.Targets) != 2 {
		t.Fatalf("details %+v", d)
	}
	one, _ := find(t, reg.For("users", []string{id1}), "lock").Preview(context.Background())
	if one.ReviewDetails().Phrase != "alice" {
		t.Fatalf("single target phrase %q", one.ReviewDetails().Phrase)
	}
	m, _ := find(t, reg.For("users", []string{id1}), "reset-mfa").Preview(context.Background())
	if m.ReviewDetails().Phrase != "" {
		t.Fatal("a mutating plan needs no typed phrase")
	}
}

func TestExecuteWritesOnceAndReplayIsRefused(t *testing.T) {
	reg, _, r := fixture(t, "")
	a := find(t, reg.For("users", []string{id1}), "lock")
	plan, err := a.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Execute(context.Background(), plan)
	if err != nil || res.Status != StatusApplied || len(res.Done) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if w := r.writes(); len(w) != 1 || w[0] != `PUT /systemusers/`+id1+` {"account_locked":true}` {
		t.Fatalf("writes %v", w)
	}
	if _, err := a.Execute(context.Background(), plan); err == nil {
		t.Fatal("replayed plan accepted")
	}
	if len(r.writes()) != 1 {
		t.Fatal("replay wrote")
	}
}

func TestForeignAndInvalidatedPlansAreRefused(t *testing.T) {
	reg, s, r := fixture(t, "")
	a := find(t, reg.For("users", []string{id1}), "lock")
	foreign := session.NewPlan(s, session.NewAction([]string{"jc", "users", "lock"}, []string{id1}, []byte(`{"account_locked":true}`)), nil, "")
	if _, err := a.Execute(context.Background(), foreign); err == nil {
		t.Fatal("plan this provider did not create was executed")
	}
	// another registry's plan
	other, _, _ := fixture(t, "")
	op, _ := find(t, other.For("users", []string{id1}), "lock").Preview(context.Background())
	if _, err := a.Execute(context.Background(), op); err == nil {
		t.Fatal("another provider's plan was executed")
	}
	// invalidated (screen left)
	p, _ := a.Preview(context.Background())
	p.Invalidate()
	if _, err := a.Execute(context.Background(), p); err == nil {
		t.Fatal("invalidated plan executed")
	}
	if _, err := a.Execute(context.Background(), nil); err == nil {
		t.Fatal("nil plan executed")
	}
	if len(r.writes()) != 0 {
		t.Fatalf("writes %v", r.writes())
	}
}

func TestRunAfterConfirmationAndReplay(t *testing.T) {
	reg, s, r := fixture(t, "")
	a := find(t, reg.For("users", []string{id1}), "lock")
	plan, _ := a.Preview(context.Background())
	var confirmed session.Action
	// This is what component.Confirm does on "y".
	if err := plan.Execute(s, func(x session.Action) { confirmed = x }); err != nil {
		t.Fatal(err)
	}
	if len(r.writes()) != 0 {
		t.Fatal("confirmation alone must not write")
	}
	if res, err := a.Run(context.Background(), confirmed); err != nil || res.Status != StatusApplied {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := a.Run(context.Background(), confirmed); err == nil {
		t.Fatal("replayed confirmed action ran twice")
	}
	forged := session.NewAction([]string{"jc", "users", "lock"}, []string{id1}, []byte(`{"account_locked":true}`))
	if _, err := a.Run(context.Background(), forged); err == nil {
		t.Fatal("forged action ran")
	}
	if len(r.writes()) != 1 {
		t.Fatalf("writes %v", r.writes())
	}
}

func TestAsyncResultIsNeverApplied(t *testing.T) {
	reg, _, _ := fixture(t, "")
	reg.ops[1].Done = StatusQueued
	a := find(t, reg.For("users", []string{id1}), "reset-mfa")
	p, _ := a.Preview(context.Background())
	res, err := a.Execute(context.Background(), p)
	if err != nil || res.Status != StatusQueued || !strings.Contains(res.Message, "not necessarily run") {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTargetRequiredAndValidated(t *testing.T) {
	reg, _, _ := fixture(t, "")
	reg.ops = append(reg.ops, Op{Name: "bind", Path: []string{"jc", "users", "lock"}, Resources: []string{"groups"}, TargetKinds: []string{"user_group"},
		Build: func(ctx context.Context, rd Reader, p Params) (Built, error) {
			return Built{After: map[string]any{"id": p.Target.ID}, Steps: []Step{{ID: p.IDs[0], Req: Request{API: V1, Call: Update, Path: "/x", Body: 1}}}}, nil
		}})
	a := find(t, reg.For("groups", []string{id1}), "bind")
	if _, err := a.Preview(context.Background()); err == nil {
		t.Fatal("preview without a target")
	}
	for _, bad := range []Target{{"device", id2}, {"user_group", "../x"}, {}} {
		if _, err := a.WithTarget(bad).Preview(context.Background()); err == nil {
			t.Fatalf("accepted target %+v", bad)
		}
	}
	if _, err := a.WithTarget(Target{"user_group", id2}).Preview(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPartialFailureIsReportedPerTarget(t *testing.T) {
	reg, _, _ := fixture(t, "")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPut && strings.HasSuffix(q.URL.Path, id2) {
			http.Error(w, `{"message":"no"}`, http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()
	reg.clients.V1 = func() (*api.V1Client, error) { c := api.NewV1ClientWithKey("k"); c.BaseURL = ts.URL; return c, nil }
	a := find(t, reg.For("users", []string{id1, id2}), "lock")
	p, err := a.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Execute(context.Background(), p)
	if err == nil || res.Status != StatusPartial || len(res.Done) != 1 || len(res.Failed) != 1 || res.Failed[0].ID != id2 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestOutstandingPreviewsAreBounded(t *testing.T) {
	reg, _, _ := fixture(t, "")
	a := find(t, reg.For("users", []string{id1}), "lock")
	first, _ := a.Preview(context.Background())
	for i := 0; i < maxOutstanding; i++ {
		if _, err := a.Preview(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Execute(context.Background(), first); err == nil {
		t.Fatal("expired preview still executes")
	}
}
