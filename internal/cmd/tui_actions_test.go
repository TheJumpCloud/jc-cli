package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	tuifetch "github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

const (
	cU   = "aaa111aaa111aaa111aaa111" // user
	cV   = "bbb222bbb222bbb222bbb222" // user
	cD   = "dddd44dddd44dddd44dddd44" // device
	cD2  = "eeee55eeee55eeee55eeee55" // device
	cC   = "ccc333ccc333ccc333ccc333" // command
	cG   = "a9a9a9a9a9a9a9a9a9a9a9a9" // group (not a device)
	cUG  = "1a1a1a1a1a1a1a1a1a1a1a1a" // user group
	cDG  = "3c3c3c3c3c3c3c3c3c3c3c3c" // device group
	cApp = "2b2b2b2b2b2b2b2b2b2b2b2b" // application
)

type wireReq struct{ Method, Path, Body string }

type wireRec struct {
	mu     sync.Mutex
	all    []wireReq
	locked map[string]bool
}

func (r *wireRec) writes() []wireReq {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []wireReq
	for _, q := range r.all {
		if q.Method != http.MethodGet {
			out = append(out, q)
		}
	}
	return out
}

// newWireServer answers every endpoint the CLI and the adapters touch and
// records the requests. Devices other than cD, and groups, do not exist under /systems.
func newWireServer(t *testing.T) (*httptest.Server, *wireRec) {
	t.Helper()
	rec := &wireRec{locked: map[string]bool{}}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := ""
		if len(b) > 0 {
			var v any
			if err := json.Unmarshal(b, &v); err != nil {
				t.Errorf("non-JSON body %q", b)
			}
			n, _ := json.Marshal(v)
			body = string(n)
		}
		rec.mu.Lock()
		rec.all = append(rec.all, wireReq{r.Method, r.URL.Path, body})
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut && len(parts) == 2 && parts[0] == "systemusers" {
			var v map[string]any
			_ = json.Unmarshal(b, &v)
			rec.locked[parts[1]], _ = v["account_locked"].(bool)
		}
		locked := len(parts) == 2 && rec.locked[parts[1]]
		rec.mu.Unlock()
		if r.Method != http.MethodGet {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if len(parts) != 2 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if parts[0] == "systems" && parts[1] != cD && parts[1] != cD2 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
			return
		}
		out, _ := json.Marshal(map[string]any{"_id": parts[1], "username": "alice", "hostname": "JDOE-MBP", "name": "Update Agents", "displayLabel": "Slack", "account_locked": locked})
		_, _ = w.Write(out)
	}))
	t.Cleanup(ts.Close)
	return ts, rec
}

func runCLI(t *testing.T, url string, argv ...string) {
	t.Helper()
	setupUsersTest(t)
	overrideV1Client(t, url)
	overrideV2Client(t, url)
	cmd := NewRootCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(argv)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("jc %v: %v", argv, err)
	}
}

func testClients(url string) actions.Clients {
	return actions.Clients{
		V1: func() (*api.V1Client, error) { c := api.NewV1ClientWithKey("k"); c.BaseURL = url; return c, nil },
		V2: func() (*api.V2Client, error) { c := api.NewV2ClientWithKey("k"); c.BaseURL = url; return c, nil },
	}
}

func testSession(role string) *session.Session {
	return session.New(session.Options{Profile: "default", Role: role, Lookup: tuiCommandClass})
}

type contract struct {
	name     string
	cli      [][]string // one CLI invocation per ID (the CLI has no multi-ID form for these)
	resource string
	ids      []string
	action   string
	target   actions.Target
	path     string // canonical CLI leaf
}

func contracts() []contract {
	return []contract{
		{"users lock", [][]string{{"users", "lock", cU, "--force"}}, "users", []string{cU}, "lock", actions.Target{}, "jc users lock"},
		{"users unlock", [][]string{{"users", "unlock", cU, "--force"}}, "users", []string{cU}, "unlock", actions.Target{}, "jc users unlock"},
		{"users reset-mfa", [][]string{{"users", "reset-mfa", cU, "--force"}}, "users", []string{cU}, "reset-mfa", actions.Target{}, "jc users reset-mfa"},
		{"users reset-password", [][]string{{"users", "reset-password", cU, "--force"}}, "users", []string{cU}, "reset-password", actions.Target{}, "jc users reset-password"},
		{"users delete", [][]string{{"users", "delete", cU, "--force"}}, "users", []string{cU}, "delete", actions.Target{}, "jc users delete"},
		{"bulk users delete", [][]string{{"users", "delete", cU, "--force"}, {"users", "delete", cV, "--force"}}, "users", []string{cU, cV}, "delete", actions.Target{}, "jc users delete"},
		{"bulk users lock", [][]string{{"users", "lock", cU, "--force"}, {"users", "lock", cV, "--force"}}, "users", []string{cU, cV}, "lock", actions.Target{}, "jc users lock"},
		{"devices lock", [][]string{{"devices", "lock", cD, "--force"}}, "devices", []string{cD}, "lock", actions.Target{}, "jc devices lock"},
		{"devices restart", [][]string{{"devices", "restart", cD, "--force"}}, "devices", []string{cD}, "restart", actions.Target{}, "jc devices restart"},
		{"devices erase", [][]string{{"devices", "erase", cD, "--confirm-erase", "--force"}}, "devices", []string{cD}, "erase", actions.Target{}, "jc devices erase"},
		{"devices delete", [][]string{{"devices", "delete", cD, "--force"}}, "devices", []string{cD}, "delete", actions.Target{}, "jc devices delete"},
		{"bulk devices delete", [][]string{{"devices", "delete", cD, "--force"}, {"devices", "delete", cD2, "--force"}}, "devices", []string{cD, cD2}, "delete", actions.Target{}, "jc devices delete"},
		{"commands run on device", [][]string{{"commands", "run", cC, "--on", cD, "--force"}}, "commands", []string{cC}, "run", actions.Target{Kind: "device", ID: cD}, "jc commands run"},
		{"commands run on group", [][]string{{"commands", "run", cC, "--on", cG, "--force"}}, "commands", []string{cC}, "run", actions.Target{Kind: "device_group", ID: cG}, "jc commands run"},
		{"graph bind group to app", [][]string{{"graph", "bind", "--from", "user_group:" + cUG, "--to", "application:" + cApp}}, "user-groups", []string{cUG}, "bind", actions.Target{Kind: "application", ID: cApp}, "jc graph bind"},
		{"graph unbind group from app", [][]string{{"graph", "unbind", "--from", "user_group:" + cUG, "--to", "application:" + cApp, "--force"}}, "user-groups", []string{cUG}, "unbind", actions.Target{Kind: "application", ID: cApp}, "jc graph unbind"},
		{"graph bind user to device alias", [][]string{{"graph", "bind", "--from", "user:" + cU, "--to", "device:" + cD}}, "users", []string{cU}, "bind", actions.Target{Kind: "device", ID: cD}, "jc graph bind"},
		{"graph unbind app from user group", [][]string{{"graph", "unbind", "--from", "application:" + cApp, "--to", "user_group:" + cUG, "--force"}}, "apps", []string{cApp}, "unbind", actions.Target{Kind: "user_group", ID: cUG}, "jc graph unbind"},
		{"graph unbind device group from user", [][]string{{"graph", "unbind", "--from", "device_group:" + cDG, "--to", "user:" + cU, "--force"}}, "device-groups", []string{cDG}, "unbind", actions.Target{Kind: "user", ID: cU}, "jc graph unbind"},
		{"group add users", [][]string{{"groups", "add-member", cUG, "--user", cU}, {"groups", "add-member", cUG, "--user", cV}}, "users", []string{cU, cV}, "add-to-group", actions.Target{Kind: "user_group", ID: cUG}, "jc groups add-member"},
		{"group add device", [][]string{{"groups", "add-member", cDG, "--device", cD}}, "devices", []string{cD}, "add-to-group", actions.Target{Kind: "device_group", ID: cDG}, "jc groups add-member"},
	}
}

func offered(t *testing.T, s *session.Session, c contract) actions.Action {
	t.Helper()
	for _, a := range actions.For(s, c.resource, c.ids) {
		if a.Name == c.action && (c.target.Kind == "" || hasKind(a.TargetKinds, c.target.Kind)) {
			return a.WithTarget(c.target)
		}
	}
	t.Fatalf("%s: %s not offered for %s", c.name, c.action, c.resource)
	return actions.Action{}
}

func hasKind(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

// TestTUIActionWireMatchesCLI: the HTTP method, path and payload of every
// registered action equals what the CLI command sends, via both execution
// paths (Execute and the confirm-callback Run), and the class is the CLI's.
func TestTUIActionWireMatchesCLI(t *testing.T) {
	for _, c := range contracts() {
		for _, mode := range []string{"execute", "run"} {
			t.Run(c.name+"/"+mode, func(t *testing.T) {
				cliSrv, cliRec := newWireServer(t)
				for _, argv := range c.cli {
					runCLI(t, cliSrv.URL, argv...)
				}
				want := cliRec.writes()
				if len(want) == 0 {
					t.Fatal("CLI sent no write")
				}

				srv, rec := newWireServer(t)
				s := testSession("")
				s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
				a := offered(t, s, c)
				if a.Class != commandClass[c.path] || a.Destructive != (commandClass[c.path] == ClassDestructive) {
					t.Fatalf("class %q, manifest %q", a.Class, commandClass[c.path])
				}
				plan, err := a.Preview(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if w := rec.writes(); len(w) != 0 {
					t.Fatalf("Preview sent writes: %v", w)
				}
				d := plan.ReviewDetails()
				if d.Class != commandClass[c.path] || (d.Class == ClassDestructive) != (d.Phrase != "") {
					t.Fatalf("details class %q phrase %q", d.Class, d.Phrase)
				}
				var res actions.Result
				if mode == "execute" {
					res, err = a.Execute(context.Background(), plan)
				} else {
					var confirmed session.Action
					if err = plan.Execute(s, func(x session.Action) { confirmed = x }); err != nil {
						t.Fatal(err)
					}
					if w := rec.writes(); len(w) != 0 {
						t.Fatalf("confirmation wrote: %v", w)
					}
					res, err = a.Run(context.Background(), confirmed)
				}
				if err != nil {
					t.Fatalf("%+v %v", res, err)
				}
				if got := rec.writes(); !reflect.DeepEqual(got, want) {
					t.Fatalf("adapter wire differs from CLI\n adapter: %v\n     cli: %v", got, want)
				}
				if _, err := a.Execute(context.Background(), plan); err == nil {
					t.Fatal("replayed plan was accepted")
				}
				if len(rec.writes()) != len(want) {
					t.Fatal("replay wrote")
				}
			})
		}
	}
}

func TestTUIAsyncActionsReportQueued(t *testing.T) {
	for _, c := range contracts() {
		async := strings.HasPrefix(c.path, "jc devices") && c.action != "delete" || c.path == "jc commands run"
		if !async {
			continue
		}
		srv, _ := newWireServer(t)
		s := testSession("")
		s.WithActions(newTUIActions(s, testClients(srv.URL), NewRootCmd()))
		a := offered(t, s, c)
		p, err := a.Preview(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.Execute(context.Background(), p)
		if err != nil || res.Status != actions.StatusQueued || strings.Contains(strings.ToLower(res.Message), "applied") {
			t.Fatalf("%s: %+v %v", c.name, res, err)
		}
	}
}

// A v1 PUT can answer 200 and change nothing; the lock result must come from a read-back.
func TestTUIUserLockVerifiesPostcondition(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"username":"alice","account_locked":false}`)) // PUT "succeeds", state never changes
	}))
	defer ts.Close()
	s := testSession("")
	s.WithActions(newTUIActions(s, testClients(ts.URL), NewRootCmd()))
	a := offered(t, s, contracts()[0])
	p, err := a.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Execute(context.Background(), p)
	if err == nil || res.Status != actions.StatusUnverified {
		t.Fatalf("a no-op 200 was reported as success: %+v %v", res, err)
	}
}

func TestTUIActionsRegisteredAgainstRealLeaves(t *testing.T) {
	root := NewRootCmd()
	if got, want := len(registeredTUIOps(root)), len(tuiActionOps()); got != want {
		t.Fatalf("%d of %d ops registered against real leaves", got, want)
	}
	// A leaf that does not exist, or whose annotation disagrees with the manifest, is dropped.
	bogus := &cobra.Command{Use: "jc"}
	if len(registeredTUIOps(bogus)) != 0 {
		t.Fatal("ops registered without real leaves")
	}
	u := &cobra.Command{Use: "users"}
	lock := &cobra.Command{Use: "lock", Run: func(*cobra.Command, []string) {}, Annotations: map[string]string{AnnotationClass: ClassReadOnly}}
	u.AddCommand(lock)
	r := &cobra.Command{Use: "jc"}
	r.AddCommand(u)
	for _, op := range registeredTUIOps(r) {
		t.Fatalf("registered %v despite a mismatched class annotation", op.Path)
	}
	// Every contract case is for a registered, classified op.
	for _, c := range contracts() {
		if commandClass[c.path] == "" {
			t.Fatalf("%s has no class", c.path)
		}
	}
}

func TestTUIActionsNeedProviderAndWritableSession(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("active_profile", "staging")
	viper.Set("profiles.staging.org_id", "org1")
	s := newTUISession()
	if got := actions.For(s, "users", []string{cU}); got != nil {
		t.Fatalf("actions advertised with no provider: %v", got)
	}
	installTUIActions(s)
	if len(actions.For(s, "users", []string{cU})) == 0 {
		t.Fatal("installed provider offered nothing to a writable session")
	}
	viper.Set("profiles.ro.org_id", "org2")
	viper.Set("profiles.ro.auth_profile_role", "read_only")
	viper.Set("active_profile", "ro")
	ro := newTUISession()
	installTUIActions(ro)
	for _, res := range []string{"users", "devices", "commands", "user-groups", "device-groups", "apps"} {
		if got := actions.For(ro, res, []string{cU}); got != nil {
			t.Fatalf("read_only session offered writes for %s: %v", res, got)
		}
	}
	// Unknown resources and unsupported selections are unavailable.
	if actions.For(s, "policies", []string{cU}) != nil || actions.For(s, "users", []string{"alice"}) != nil {
		t.Fatal("unsupported action offered")
	}
}

func TestTUIPinnedClientsUseSessionHostsAndRefuseDrift(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("active_profile", "staging")
	viper.Set("profiles.staging.org_id", "org1")
	s := newTUISession()
	var gotKey string
	s.Fetcher().NewV1Client = func() (*api.V1Client, error) { gotKey = "session-fetcher"; return api.NewV1ClientWithKey("k"), nil }
	s.Fetcher().NewV2Client = func() (*api.V2Client, error) { return api.NewV2ClientWithKey("k"), nil }
	c := pinnedActionClients(s)
	v1, err := c.V1()
	if err != nil || gotKey != "session-fetcher" {
		t.Fatalf("not built from the session fetcher: %v", err)
	}
	if v1.BaseURL != s.Hosts().V1 {
		t.Fatalf("v1 base %q, session host %q", v1.BaseURL, s.Hosts().V1)
	}
	v2, _ := c.V2()
	if v2.BaseURL != s.Hosts().V2 {
		t.Fatalf("v2 base %q, session host %q", v2.BaseURL, s.Hosts().V2)
	}
	// The process-global profile, org or region moved after the session started.
	for _, drift := range []func(){
		func() { viper.Set("active_profile", "other") },
		func() { viper.Set("profiles.staging.org_id", "org2") },
		func() { viper.Set("region", "eu") },
	} {
		viper.Set("active_profile", "staging")
		viper.Set("profiles.staging.org_id", "org1")
		viper.Set("region", "")
		drift()
		if _, err := c.V1(); err == nil {
			t.Fatal("v1 client built after the identity drifted")
		}
		if _, err := c.V2(); err == nil {
			t.Fatal("v2 client built after the identity drifted")
		}
	}
	if (tuifetch.Identity{}) == s.Fetcher().Identity() {
		t.Fatal("session fetcher has no identity")
	}
}

func TestTUIAdaptersNeverDriveCobraOrShell(t *testing.T) {
	src, err := os.ReadFile("tui_actions.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"SetArgs(", ".Execute(", "exec.Command", "os/exec", "viper.Set(", "newRootCmdForRecipeStep", "\"--plan\""} {
		if strings.Contains(string(src), banned) {
			t.Errorf("tui_actions.go must not use %s", banned)
		}
	}
	var sens []string
	for _, op := range tuiActionOps() {
		if op.Name == "reset-password" {
			sens = op.Sensitive
		}
	}
	if !reflect.DeepEqual(sens, []string{"password"}) {
		t.Fatalf("reset-password must declare its password path sensitive, got %v", sens)
	}
}

// The CLI treats 409 "already a member" as success; so does the adapter.
func TestTUIGroupAddToleratesAlreadyMember(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"exists"}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"Engineering"}`))
	}))
	defer ts.Close()
	s := testSession("")
	s.WithActions(newTUIActions(s, testClients(ts.URL), NewRootCmd()))
	c := contracts()[len(contracts())-2]
	a := offered(t, s, c)
	p, err := a.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res, err := a.Execute(context.Background(), p); err != nil || res.Status != actions.StatusApplied || len(res.Done) != len(c.ids) {
		t.Fatalf("%+v %v", res, err)
	}
}
