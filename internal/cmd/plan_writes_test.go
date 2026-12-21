package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/viper"

	"github.com/TheJumpCloud/jc-cli/internal/plan"
)

const (
	planUserID   = "aaa111aaa111aaa111aaa111"
	planGroupAID = "bbb222bbb222bbb222bbb222"
	planGroupBID = "ccc333ccc333ccc333ccc333"
	planGroupCID = "ddd444ddd444ddd444ddd444"
)

// planWritesServer serves one user who is in groups A and C but not B, and
// records every request.
type planWritesServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []recordedRequest
}

func (s *planWritesServer) seen() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedRequest(nil), s.reqs...)
}

func startPlanWritesServer(t *testing.T) *planWritesServer {
	t.Helper()
	s := &planWritesServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.reqs = append(s.reqs, recordedRequest{Method: r.Method, Path: r.URL.Path, Body: body})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		user := map[string]any{"_id": planUserID, "username": "qa-plan-user"}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/usergroups/"+planGroupBID+"/members":
			// The user is not in B: the API answers a remove with 404.
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/systemusers/"+planUserID:
			_ = json.NewEncoder(w).Encode(user)
		case r.Method == http.MethodGet && r.URL.Path == "/systemusers":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{user}, "totalCount": 1})
		case r.Method == http.MethodGet && r.URL.Path == "/usergroups":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"id": planGroupAID, "name": "qa-plan-group-a"},
				map[string]any{"id": planGroupBID, "name": "qa-plan-group-b"},
				map[string]any{"id": planGroupCID, "name": "qa-plan-group-c"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/users/"+planUserID+"/memberof":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"id": planGroupAID, "type": "user_group"},
				map[string]any{"id": planGroupCID, "type": "user_group"},
			})
		case r.Method == http.MethodGet:
			http.NotFound(w, r)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func runPlanWrites(t *testing.T, args ...string) (*planWritesServer, string, string, error) {
	t.Helper()
	setupUsersTest(t)
	t.Cleanup(func() {
		viper.Set("plan", false)
		viper.Set("force", false)
	})
	overrideIsStdinPiped(t, true)
	srv := startPlanWritesServer(t)
	overrideV1Client(t, srv.URL)
	overrideV2Client(t, srv.URL)

	root := NewRootCmd()
	var out, errBuf bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetArgs(args)
	err := root.Execute()
	return srv, out.String(), errBuf.String(), err
}

func exitCodeOf(err error) int {
	var e *ExitError
	if errors.As(err, &e) {
		return e.Code
	}
	return -1
}

func noWrites(t *testing.T, srv *planWritesServer, args []string) {
	t.Helper()
	for _, r := range srv.seen() {
		if r.Method != http.MethodGet {
			t.Errorf("%v made a %s request to %s", args, r.Method, r.Path)
		}
	}
}

func TestPlanWrites_ResetsAndRemoveAll(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		expect string
	}{
		{"reset-mfa", []string{"users", "reset-mfa", "qa-plan-user"}, "mfa"},
		{"reset-password", []string{"users", "reset-password", "qa-plan-user"}, "password"},
		{"remove-member --all", []string{"groups", "remove-member", "--all", "--user", "qa-plan-user"}, "qa-plan-group-a"},
	}
	for _, flag := range []string{"--plan", "--dry-run"} {
		for _, c := range cases {
			t.Run(flag+"/"+c.name, func(t *testing.T) {
				args := append(append([]string{}, c.args...), flag)
				srv, out, errOut, err := runPlanWrites(t, args...)
				noWrites(t, srv, args)
				if exitCodeOf(err) != plan.ExitCodePlan {
					t.Fatalf("want exit %d, got err=%v", plan.ExitCodePlan, err)
				}
				got := strings.ToLower(out + errOut)
				if !strings.Contains(got, "qa-plan-user") || !strings.Contains(got, c.expect) {
					t.Errorf("plan does not name the user and %q:\n%s", c.expect, got)
				}
			})
		}
	}
}

func TestPlanWrites_RemoveAllListsOnlyGroupsTheUserIsIn(t *testing.T) {
	srv, out, errOut, err := runPlanWrites(t, "groups", "remove-member", "--all", "--user", "qa-plan-user", "--plan")
	noWrites(t, srv, nil)
	if exitCodeOf(err) != plan.ExitCodePlan {
		t.Fatalf("want exit %d, got err=%v", plan.ExitCodePlan, err)
	}
	got := out + errOut
	for _, want := range []string{"qa-plan-group-a", "qa-plan-group-c"} {
		if !strings.Contains(got, want) {
			t.Errorf("plan does not list %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "qa-plan-group-b") {
		t.Errorf("plan lists a group the user is not in:\n%s", got)
	}
}

func TestPlanWrites_ValidationWinsOverPlan(t *testing.T) {
	for _, args := range [][]string{
		{"users", "reset-mfa", "qa-no-such-user-zz", "--plan"},
		{"users", "reset-password", "qa-no-such-user-zz", "--plan"},
		{"groups", "remove-member", "--all", "--user", "qa-no-such-user-zz", "--plan"},
		{"groups", "remove-member", "--all", "--plan"},
	} {
		srv, _, _, err := runPlanWrites(t, args...)
		noWrites(t, srv, args)
		if err == nil || exitCodeOf(err) == plan.ExitCodePlan {
			t.Errorf("%v: want a validation error, got %v", args, err)
		}
	}
}

// Without --plan the three commands still write.
func TestPlanWrites_WithoutPlanStillWrites(t *testing.T) {
	removeBody := map[string]any{"op": "remove", "type": "user", "id": planUserID}
	type write struct {
		path string
		body map[string]any
	}
	cases := []struct {
		args    []string
		want    []write
		outHas  []string
		outLack []string
	}{
		{args: []string{"users", "reset-mfa", "qa-plan-user"},
			want: []write{{"/systemusers/" + planUserID + "/resetmfa", nil}}},
		{args: []string{"users", "reset-password", "qa-plan-user"},
			want: []write{{"/systemusers/" + planUserID + "/expire", nil}}},
		// The real run tries every group; B answers 404 and is skipped.
		{args: []string{"groups", "remove-member", "--all", "--user", "qa-plan-user"},
			want: []write{
				{"/usergroups/" + planGroupAID + "/members", removeBody},
				{"/usergroups/" + planGroupBID + "/members", removeBody},
				{"/usergroups/" + planGroupCID + "/members", removeBody},
			},
			outHas:  []string{"qa-plan-group-a", "qa-plan-group-c"},
			outLack: []string{"qa-plan-group-b"}},
	}
	for _, c := range cases {
		srv, out, _, err := runPlanWrites(t, c.args...)
		if err != nil {
			t.Errorf("%v: %v", c.args, err)
		}
		var got []write
		for _, r := range srv.seen() {
			if r.Method != http.MethodGet {
				if r.Method != http.MethodPost {
					t.Errorf("%v: unexpected %s %s", c.args, r.Method, r.Path)
				}
				got = append(got, write{r.Path, r.Body})
			}
		}
		if len(got) != len(c.want) {
			t.Fatalf("%v: got %d writes %v, want %d %v", c.args, len(got), got, len(c.want), c.want)
		}
		for i := range c.want {
			if got[i].path != c.want[i].path {
				t.Errorf("%v: write %d went to %s, want %s", c.args, i+1, got[i].path, c.want[i].path)
			}
			if c.want[i].body != nil && !reflect.DeepEqual(got[i].body, c.want[i].body) {
				t.Errorf("%v: write %d body %v, want %v", c.args, i+1, got[i].body, c.want[i].body)
			}
		}
		for _, s := range c.outHas {
			if !strings.Contains(out, s) {
				t.Errorf("%v: output lacks %q:\n%s", c.args, s, out)
			}
		}
		for _, s := range c.outLack {
			if strings.Contains(out, s) {
				t.Errorf("%v: output mentions %q:\n%s", c.args, s, out)
			}
		}
	}
}
