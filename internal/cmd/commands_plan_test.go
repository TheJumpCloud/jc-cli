package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/viper"

	"github.com/TheJumpCloud/jc-cli/internal/plan"
)

const (
	planTestCommandID = "aaa111aaa111aaa111aaa111"
	planTestDeviceID  = "bbb222bbb222bbb222bbb222"
)

// commandsPlanServer answers the reads the commands writes make before they
// write (GET /commands/{id}, GET /systems/{id}) and records every request, so
// a test can assert that --plan sent nothing but GETs.
type commandsPlanServer struct {
	*httptest.Server
	command map[string]any // what GET /commands/{id} returns
	mu      sync.Mutex
	reqs    []recordedRequest
}

// recordedRequest is shared with agents_writes_test.go.

func (s *commandsPlanServer) seen() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedRequest(nil), s.reqs...)
}

func startCommandsPlanServer(t *testing.T) *commandsPlanServer {
	t.Helper()
	s := &commandsPlanServer{command: map[string]any{
		"_id": planTestCommandID, "name": "Update Agents",
		"command": "echo hi", "commandType": "linux", "user": "000000000000000000000000",
	}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, recordedRequest{Method: r.Method, Path: r.URL.Path})
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/commands/"+planTestCommandID:
			_ = json.NewEncoder(w).Encode(s.command)
		case r.Method == http.MethodGet && r.URL.Path == "/systems/"+planTestDeviceID:
			_ = json.NewEncoder(w).Encode(map[string]any{"_id": planTestDeviceID, "hostname": "JDOE-MBP"})
		default:
			// Any write lands here. Answer as the API would, so an unfixed
			// command proceeds and the recorded request is what fails the test.
			_ = json.NewEncoder(w).Encode(map[string]any{"_id": planTestCommandID})
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func runCommandsPlan(t *testing.T, args ...string) (*commandsPlanServer, string, string, error) {
	t.Helper()
	return runCommandsPlanWith(t, nil, args...)
}

// runCommandsPlanWith runs args against a fresh stub, after letting setup
// adjust it (e.g. the command GET /commands/{id} returns).
func runCommandsPlanWith(t *testing.T, setup func(*commandsPlanServer), args ...string) (*commandsPlanServer, string, string, error) {
	t.Helper()
	setupUsersTest(t)
	t.Cleanup(func() {
		viper.Set("plan", false)
		viper.Set("force", false)
	})
	// Not a TTY, as in CI and agent use.
	overrideIsStdinPiped(t, true)

	srv := startCommandsPlanServer(t)
	if setup != nil {
		setup(srv)
	}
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

// --plan must preview every `jc commands` write without sending it. Before
// this was fixed, `commands create --plan` created the command and
// `commands run --plan --force` executed it on the device.
func TestCommandsWrites_PlanMakesNoWriteRequest(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		expect string // a word the plan must contain
	}{
		{"create", []string{"commands", "create", "--name", "c", "--type", "linux", "--command", "echo hi"}, "create"},
		{"create windows", []string{"commands", "create", "--name", "c", "--type", "windows", "--command", "dir"}, "shell: powershell"},
		{"update", []string{"commands", "update", planTestCommandID, "--name", "renamed"}, "update"},
		{"delete", []string{"commands", "delete", planTestCommandID}, "delete"},
		{"run", []string{"commands", "run", planTestCommandID, "--on", planTestDeviceID}, "run"},
		{"trigger", []string{"commands", "trigger", "deploy-agents", "--data", `{"env":"prod"}`}, "trigger"},
	}
	// --force matters: without it, the no-TTY guard stops delete and run
	// before the write, which would hide the bug. The plan must also come
	// before that guard, so every case runs both with and without it.
	for _, flags := range [][]string{{"--plan", "--force"}, {"--dry-run", "--force"}, {"--plan"}} {
		for _, c := range cases {
			t.Run(strings.Join(flags, " ")+"/"+c.name, func(t *testing.T) {
				args := append(append([]string{}, c.args...), flags...)
				srv, out, errOut, err := runCommandsPlan(t, args...)

				for _, r := range srv.seen() {
					if r.Method != http.MethodGet {
						t.Errorf("%v made a %s request to %s", args, r.Method, r.Path)
					}
				}
				var exitErr *ExitError
				if !errors.As(err, &exitErr) || exitErr.Code != plan.ExitCodePlan {
					t.Errorf("%v: want exit code %d, got err=%v", args, plan.ExitCodePlan, err)
				}
				if !strings.Contains(strings.ToLower(out+errOut), c.expect) {
					t.Errorf("%v: plan does not mention %q:\nstdout=%s\nstderr=%s", args, c.expect, out, errOut)
				}
				if strings.Contains(errOut, "Cancelled") || strings.Contains(errOut, "[y/N]") {
					t.Errorf("%v: reached the confirmation step instead of planning:\n%s", args, errOut)
				}
			})
		}
	}
}

// With --output json the plan goes to stdout as JSON, so tooling and agents
// can read it — and running code on a device must be reported as irreversible.
func TestCommandsRun_PlanJSON(t *testing.T) {
	_, out, _, err := runCommandsPlan(t,
		"commands", "run", planTestCommandID, "--on", planTestDeviceID, "--plan", "--force", "--output", "json")

	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != plan.ExitCodePlan {
		t.Fatalf("want exit code %d, got err=%v", plan.ExitCodePlan, err)
	}
	var p map[string]any
	if jerr := json.Unmarshal([]byte(out), &p); jerr != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", jerr, out)
	}
	if p["reversible"] != false {
		t.Errorf("running a command must be planned as irreversible, got reversible=%v", p["reversible"])
	}
	// IDs were passed; the plan still names what runs and where.
	for _, want := range []string{"Update Agents", "JDOE-MBP", planTestCommandID, planTestDeviceID} {
		if !strings.Contains(out, want) {
			t.Errorf("plan does not mention %q:\n%s", want, out)
		}
	}
}

// Validation errors still win in plan mode: a plan for an invalid request
// would promise a write that cannot happen.
func TestCommandsWrites_PlanStillValidates(t *testing.T) {
	for _, args := range [][]string{
		{"commands", "create", "--name", "c", "--type", "linux", "--command", "x", "--shell", "cmd", "--plan"},
		{"commands", "trigger", "deploy-agents", "--data", "{", "--plan"},
	} {
		srv, _, _, err := runCommandsPlan(t, args...)
		var exitErr *ExitError
		if err == nil || (errors.As(err, &exitErr) && exitErr.Code == plan.ExitCodePlan) {
			t.Errorf("%v: want a validation error, got %v", args, err)
		}
		for _, r := range srv.seen() {
			if r.Method != http.MethodGet {
				t.Errorf("%v made a %s request", args, r.Method)
			}
		}
	}
}

// The update plan reports what the write changes, not just the flags given:
// renaming a Windows command whose stored shell is empty also sets the shell.
func TestCommandsUpdate_PlanShowsImpliedShell(t *testing.T) {
	_, out, _, err := runCommandsPlanWith(t, func(s *commandsPlanServer) {
		s.command = map[string]any{
			"_id": planTestCommandID, "name": "Win Task", "command": "dir",
			"commandType": "windows", "shell": "",
		}
	}, "commands", "update", planTestCommandID, "--name", "renamed", "--plan", "--force", "--output", "json")

	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != plan.ExitCodePlan {
		t.Fatalf("want exit code %d, got err=%v", plan.ExitCodePlan, err)
	}
	var p struct {
		Target  string   `json:"target"`
		Effects []string `json:"effects"`
	}
	if jerr := json.Unmarshal([]byte(out), &p); jerr != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", jerr, out)
	}
	joined := strings.Join(p.Effects, "\n")
	if !strings.Contains(joined, "name: Win Task → renamed") || !strings.Contains(joined, "shell: (none) → powershell") {
		t.Errorf("plan effects do not show the rename and the implied shell:\n%s", joined)
	}
	if !strings.Contains(p.Target, "Win Task") {
		t.Errorf("target should name the command, got %q", p.Target)
	}
}
