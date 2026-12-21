package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/TheJumpCloud/jc-cli/internal/plan"
)

// The repo-wide guard for "--plan never writes". Every leaf classed mutating
// or destructive is run with --plan (and --plan --force) against a stub API
// that records every request. A request other than GET fails the test, unless
// the endpoint is a POST that only reads (planGuardReadOnlyPosts).
//
// The leaves are driven generically: positional arguments and required flags
// get placeholder values. A leaf that stops before planning (it needs a file,
// a body, a special setup) is listed in planGuardUnreached with the reason, so
// that a new mutating leaf fails here until it plans, or is listed on purpose.

const planGuardID = "aaa111aaa111aaa111aaa111"

// planGuardReadOnlyPosts are POST endpoints that only read (searches, Insights
// queries, previews), matched as the exact request path. It is empty on
// purpose: no leaf sends a POST while planning today. Add an exact path only
// for a POST that cannot change anything; a suffix or prefix would also let a
// future write with the same ending through.
var planGuardReadOnlyPosts = []string{}

// planGuardUnreached lists the leaves whose generic placeholder run does not
// end in a plan (exit code 10), with the reason. They still may not write.
const planGuardReasonFile = "reads a file the generic run cannot supply (CSV, report, rule or workflow file, compose config)"
const planGuardReasonEnum = "needs a value from a catalog or enum (bundle, recipe, payload, report type, service, email type, OS family) that a placeholder cannot stand in for"
const planGuardReasonRecord = "needs a record the stub does not serve (a rule on a directory, a response shape the stub lacks)"
const planGuardReasonWrapper = "wraps another command: takes its arguments after --, plans per profile"
const planGuardReasonGraph = "graph bind and unbind need a valid source/target type pair"

var planGuardUnreached = map[string]string{
	"jc ad translation-rules bulk":          planGuardReasonFile,
	"jc alerts rules create":                planGuardReasonFile,
	"jc alerts rules update":                planGuardReasonFile,
	"jc apple-mdm payloads compose":         planGuardReasonFile,
	"jc bulk admins":                        planGuardReasonFile,
	"jc bulk device-groups":                 planGuardReasonFile,
	"jc bulk devices":                       planGuardReasonFile,
	"jc bulk user-groups":                   planGuardReasonFile,
	"jc bulk users":                         planGuardReasonFile,
	"jc reports builder create":             planGuardReasonFile,
	"jc reports builder update":             planGuardReasonFile,
	"jc reports custom create":              planGuardReasonFile,
	"jc reports custom update":              planGuardReasonFile,
	"jc reports scheduled create":           planGuardReasonFile,
	"jc reports scheduled update":           planGuardReasonFile,
	"jc workflows create":                   planGuardReasonFile,
	"jc apple-mdm ade-settings update":      planGuardReasonEnum,
	"jc apple-mdm os-update schedule":       planGuardReasonEnum,
	"jc apple-mdm payloads create-policy":   planGuardReasonEnum,
	"jc bundle apply":                       planGuardReasonEnum,
	"jc insights save":                      planGuardReasonEnum,
	"jc recipe run":                         planGuardReasonEnum,
	"jc reports export":                     planGuardReasonEnum,
	"jc windows-mdm oma-uri create-policy":  planGuardReasonEnum,
	"jc windows-mdm registry create-policy": planGuardReasonEnum,
	"jc workflows update":                   "the stub's workflow record has no DSL, and update validates the stored DSL before planning",
	"jc identity-risk settings set":         planGuardReasonRecord,
	"jc multi":                              planGuardReasonWrapper,
	"jc gsuite import-users":                "lists the users a directory could import and writes nothing; classed mutating for the name",
	"jc office365 import-users":             "lists the users a directory could import and writes nothing; classed mutating for the name",
	"jc password-policies update":           "needs a current policy that differs from the change; the stub's record yields \"no changes\" before the plan",
	"jc graph bind":                         planGuardReasonGraph,
	"jc graph unbind":                       planGuardReasonGraph,
}

var (
	planGuardRequireRE = "cobra_annotation_bash_completion_one_required_flag"
)

type planGuardServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []recordedRequest
}

func (s *planGuardServer) seen() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedRequest(nil), s.reqs...)
}

// planGuardRecord is the record the stub serves for any single resource.
func planGuardRecord() map[string]any {
	return map[string]any{
		"_id": planGuardID, "id": planGuardID, "name": "x", "username": "x",
		"email": "x@example.com", "hostname": "x", "displayName": "x", "type": "x",
	}
}

// planGuardListBodies overrides what the stub serves on collection paths for
// leaves whose lookup expects a different envelope than the default (a bare
// array on V2, {results, totalCount} on V1).
var planGuardListBodies = map[string]any{
	"jc workflows delete":                   map[string]any{"results": []any{planGuardRecord()}, "totalCount": 1},
	"jc workflows trigger":                  map[string]any{"results": []any{planGuardRecord()}, "totalCount": 1},
	"jc custom-emails delete":               planGuardRecord(),
	"jc devices settings sign-in set":       planGuardRecord(),
	"jc devices settings password-sync set": planGuardRecord(),
	"jc ad translation-rules delete":        map[string]any{"rules": []any{map[string]any{"objectId": planGuardID, "source": "x", "destination": "y"}}, "totalCount": 1},
}

// startPlanGuardServer answers GETs and records everything. v2 selects the
// shape: V2 lists are bare arrays, V1 lists are {results, totalCount}. A
// non-nil listBody replaces the collection response on both.
func startPlanGuardServer(t *testing.T, v2 bool, listBody any) *planGuardServer {
	t.Helper()
	s := &planGuardServer{}
	idPath := regexp.MustCompile(`/[0-9a-f]{24}$`)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, recordedRequest{Method: r.Method, Path: r.URL.Path})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		one := planGuardRecord()
		switch {
		case idPath.MatchString(r.URL.Path):
			_ = json.NewEncoder(w).Encode(one)
		case listBody != nil:
			_ = json.NewEncoder(w).Encode(listBody)
		case v2:
			_ = json.NewEncoder(w).Encode([]any{one})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{one}, "totalCount": 1})
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func planGuardValue(f *pflag.Flag) string {
	switch f.Value.Type() {
	case "bool":
		return "true"
	case "int", "int32", "int64", "uint", "uint32", "uint64", "float32", "float64":
		return "1"
	case "duration":
		return "1m"
	}
	return planGuardID
}

// planGuardWith gives the arguments (after the command path) for leaves that
// need more than placeholders to get as far as planning: a field to change, a
// valid enum value. The placeholder is planGuardID.
var planGuardWith = map[string][]string{
	"jc alerts bulk-update":                      {"--set-status", "resolved", "--severity", "high"},
	"jc identity-risk events resolve":            {planGuardID, "--state", "safe"},
	"jc privileged-access databases update":      {planGuardID, "--name", "n"},
	"jc privileged-access websites update":       {planGuardID, "--name", "n"},
	"jc privileged-access blocking-rules update": {planGuardID, "--name", "n"},
	"jc privileged-access servers update":        {planGuardID, "--name", "n"},
	"jc notification-channels create":            {"--name", "n", "--type", "webhook", "--url", "https://example.com/hook"},
	"jc password-vault websites create":          {"n", "--uri", "https://example.com"},
	"jc custom-emails update":                    {"password_expiration", "--subject", "x"},
	"jc custom-emails delete":                    {"password_expiration"},
	"jc devices settings sign-in set":            {"--os", "windows", "--enabled=true"},
	"jc insights reports request":                {"os-version"},
	"jc apple-mdm lost-mode enable":              {planGuardID, planGuardID, "--message", "x"},
	"jc password-policies set-precedence":        {planGuardID + "=1"},
	"jc workflows delete":                        {planGuardID},
	"jc workflows trigger":                       {planGuardID},
	"jc ad translation-rules delete":             {planGuardID, planGuardID},
	"jc devices settings password-sync set":      {"--enabled=true"},
	"jc access-requests update":                  {planGuardID, "--remarks", "x"},
	"jc ad update":                               {planGuardID, "--use-case", "x"},
	"jc admins update":                           {planGuardID, "--role", "x"},
	"jc agent-groups add-member":                 {planGuardID, "--agent", planGuardID},
	"jc agent-groups remove-member":              {planGuardID, "--agent", planGuardID},
	"jc agent-groups assign-app":                 {planGuardID, "--app", planGuardID},
	"jc agent-groups unassign-app":               {planGuardID, "--app", planGuardID},
	"jc agent-groups create":                     {"--name", "g"},
	"jc agent-groups update":                     {planGuardID, "--name", "g"},
	"jc agents credentials create":               {planGuardID, "--stdout"},
	"jc agents credentials update":               {planGuardID, planGuardID, "--auth-method", "client_secret_basic"},
	"jc agents register":                         {"--name", "n", "--email", "a@example.com", "--owner", planGuardID},
	"jc agents update":                           {planGuardID, "--name", "n"},
	"jc alerts bulk-delete":                      {"--status", "open"},
	"jc alerts status":                           {planGuardID, "open"},
	"jc alerts rules status":                     {planGuardID, "enabled"},
	"jc apple-mdm erase":                         {planGuardID, planGuardID, "--confirm-erase"},
	"jc custom-emails create":                    {"--type", "password_expiration", "--subject", "x"},
	"jc service-accounts create":                 {"--name", "n", "--role", "x", "--auth-type", "api_key"},
	"jc service-accounts rotate":                 {planGuardID, "--auth-type", "api_key"},
	"jc user-states create":                      {"--user", planGuardID, "--state", "suspended", "--start-date", "2030-01-01"},
	"jc ldap samba-domain-update":                {planGuardID, "--domain-id", planGuardID, "--name", "n"},
	"jc ad translation-rules update":             {planGuardID, planGuardID, "--source", "x"},
	"jc apple-mdm update":                        {planGuardID, "--name", "n"},
	"jc apps update":                             {planGuardID, "--display-label", "x"},
	"jc assets accessories create":               {"--field", "Name=x"},
	"jc assets accessories update":               {planGuardID, "--field", "Name=x"},
	"jc assets devices create":                   {"--field", "Name=x"},
	"jc assets devices update":                   {planGuardID, "--field", "Name=x"},
	"jc assets locations create":                 {"--field", "Name=x"},
	"jc assets locations update":                 {planGuardID, "--field", "Name=x"},
	"jc auth-policies update":                    {planGuardID, "--name", "n"},
	"jc commands update":                         {planGuardID, "--name", "n"},
	"jc devices update":                          {planGuardID, "--displayName", "n"},
	"jc devices delete":                          {planGuardID},
	"jc devices erase":                           {planGuardID, "--confirm-erase"},
	"jc graph bind":                              {"--from", "user_group:" + planGuardID, "--to", "user:" + planGuardID},
	"jc graph unbind":                            {"--from", "user_group:" + planGuardID, "--to", "user:" + planGuardID},
	"jc groups add-member":                       {planGuardID, "--user", planGuardID},
	"jc groups remove-member":                    {planGuardID, "--user", planGuardID},
	"jc groups device delete":                    {planGuardID},
	"jc groups device update":                    {planGuardID, "--name", "n"},
	"jc groups user delete":                      {planGuardID},
	"jc groups user update":                      {planGuardID, "--name", "n"},
	"jc identity-providers delete":               {planGuardID},
	"jc identity-providers update":               {planGuardID, "--name", "n"},
	"jc iplists update":                          {planGuardID, "--name", "n"},
	"jc ldap update":                             {planGuardID, "--name", "n"},
	"jc notification-channels update":            {planGuardID, "--name", "n"},
	"jc org update":                              {planGuardID, "--name", "n"},
	"jc password-policies update":                {planGuardID, "--disable", "expiration"},
	"jc policies update":                         {planGuardID, "--name", "n"},
	"jc policy-groups update":                    {planGuardID, "--name", "n"},
	"jc radius update":                           {planGuardID, "--name", "n"},
	"jc roles update":                            {planGuardID, "--name", "n"},
	"jc saas-management update":                  {planGuardID, "--status", "x"},
	"jc saved-views update":                      {planGuardID, "--name", "n"},
	"jc software update":                         {planGuardID, "--name", "n"},
	"jc users delete":                            {planGuardID},
	"jc users update":                            {planGuardID, "--department", "x"},
	"jc windows-mdm oma-uri create-policy":       {"--name", "n", "--setting", "x"},
	"jc windows-mdm registry create-policy":      {"--name", "n", "--key", `location=SOFTWARE\X,name=N,type=DWORD,data=1`},
}

// planGuardArgs builds the argument list for a leaf: its path, then either the
// planGuardWith arguments or one placeholder per positional argument and a
// placeholder for each required flag.
func planGuardArgs(c *cobra.Command) []string {
	args := strings.Fields(strings.TrimPrefix(c.CommandPath(), "jc"))
	if with, ok := planGuardWith[c.CommandPath()]; ok {
		return append(args, with...)
	}
	prev := ""
	for _, tok := range strings.Fields(c.Use)[1:] {
		isFlagValue := strings.HasPrefix(prev, "--")
		prev = tok
		if isFlagValue || strings.HasPrefix(tok, "-") {
			continue
		}
		if strings.HasPrefix(tok, "<") || (strings.HasPrefix(tok, "[") && tok != "[flags]") {
			args = append(args, planGuardID)
		}
	}
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if _, ok := f.Annotations[planGuardRequireRE]; ok {
			args = append(args, "--"+f.Name, planGuardValue(f))
		}
	})
	return args
}

func planGuardIsReadPost(path string) bool {
	for _, p := range planGuardReadOnlyPosts {
		if path == p {
			return true
		}
	}
	return false
}

func runPlanGuard(t *testing.T, args []string, listBody any) (writes []recordedRequest, exit int, err error) {
	t.Helper()
	setupUsersTest(t)
	t.Cleanup(func() {
		viper.Set("plan", false)
		viper.Set("force", false)
	})
	overrideIsStdinPiped(t, true)

	v1 := startPlanGuardServer(t, false, listBody)
	v2 := startPlanGuardServer(t, true, listBody)
	overrideV1Client(t, v1.URL)
	overrideV2Client(t, v2.URL)
	// Clients built outside newV1Client/newV2Client must not reach the real API.
	t.Setenv("JC_API_KEY", "test-key-1234")
	t.Setenv("JC_API_BASE_URL", v1.URL)
	t.Setenv("JC_API_V2_BASE_URL", v2.URL)
	t.Setenv("JC_INSIGHTS_BASE_URL", v2.URL+"/insights/directory/v1")
	t.Setenv("JC_OAUTH_TOKEN_URL", v2.URL+"/oauth/token")

	root := NewRootCmd()
	var out, errBuf bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(args)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = root.ExecuteContext(ctx)

	for _, srv := range []*planGuardServer{v1, v2} {
		for _, r := range srv.seen() {
			if r.Method != http.MethodGet && !(r.Method == http.MethodPost && planGuardIsReadPost(r.Path)) {
				writes = append(writes, r)
			}
		}
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		exit = exitErr.Code
	}
	return writes, exit, err
}

// planGuardVariants are extra argument lists for branches behind a flag that
// the one-run-per-leaf loop never reaches. Each must end in a plan without a
// write. "@FILE" is replaced by a file holding one placeholder identifier.
var planGuardVariants = [][]string{
	{"groups", "remove-member", "--all", "--user", planGuardID},
	{"groups", "remove-member", planGuardID, "--device", planGuardID},
	{"users", "reset-mfa", "--from-file", "@FILE"},
	{"users", "reset-password", "--from-file", "@FILE"},
	{"users", "delete", "--from-file", "@FILE"},
}

func TestPlanNeverWrites_FlagBranches(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ids.txt")
	if err := os.WriteFile(file, []byte(planGuardID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, variant := range planGuardVariants {
		for _, flags := range [][]string{{"--plan"}, {"--dry-run"}, {"--plan", "--force"}} {
			var args []string
			for _, a := range variant {
				if a == "@FILE" {
					a = file
				}
				args = append(args, a)
			}
			args = append(args, flags...)
			t.Run(strings.Join(variant, " ")+" "+strings.Join(flags, " "), func(t *testing.T) {
				writes, exit, err := runPlanGuard(t, args, nil)
				for _, w := range writes {
					t.Errorf("%v sent %s %s: --plan must not write", args, w.Method, w.Path)
				}
				if exit != plan.ExitCodePlan {
					t.Errorf("%v: exit %d (%v), want %d: the variant must reach its plan", args, exit, err, plan.ExitCodePlan)
				}
			})
		}
	}
}

func TestPlanNeverWrites_EveryMutatingLeaf(t *testing.T) {
	var leaves []*cobra.Command
	walkLeaves(NewRootCmd(), func(c *cobra.Command) {
		switch c.Annotations[AnnotationClass] {
		case ClassMutating, ClassDestructive:
			leaves = append(leaves, c)
		}
	})
	if len(leaves) == 0 {
		t.Fatal("no mutating or destructive leaves found")
	}

	reached := map[string]bool{}
	for _, leaf := range leaves {
		path := leaf.CommandPath()
		base := planGuardArgs(leaf)
		for _, flags := range [][]string{{"--plan"}, {"--dry-run"}, {"--plan", "--force"}} {
			args := append(append([]string{}, base...), flags...)
			t.Run(path+" "+strings.Join(flags, " "), func(t *testing.T) {
				writes, exit, err := runPlanGuard(t, args, planGuardListBodies[path])
				for _, w := range writes {
					t.Errorf("%v sent %s %s: --plan must not write (add the plan check before the write, "+
						"or allowlist the endpoint in planGuardReadOnlyPosts if it only reads)", args, w.Method, w.Path)
				}
				if exit == plan.ExitCodePlan {
					reached[path] = true
				} else if err != nil && flags[0] == "--plan" && len(flags) == 1 {
					t.Logf("%v: %v", args, err)
				}
			})
		}
	}

	// Every leaf must plan, or be listed with the reason it cannot.
	var unlisted, stale []string
	for _, leaf := range leaves {
		path := leaf.CommandPath()
		if _, ok := planGuardUnreached[path]; ok {
			if reached[path] {
				stale = append(stale, path)
			}
			continue
		}
		if !reached[path] {
			unlisted = append(unlisted, path)
		}
	}
	live := map[string]bool{}
	for _, leaf := range leaves {
		live[leaf.CommandPath()] = true
	}
	for path := range planGuardUnreached {
		if !live[path] {
			stale = append(stale, path+" (no such mutating leaf)")
		}
	}
	sort.Strings(unlisted)
	sort.Strings(stale)
	if len(unlisted) > 0 {
		t.Errorf("these mutating or destructive leaves did not end in a plan (exit %d) when run with --plan "+
			"and placeholder arguments. Make --plan work for them, or add them to planGuardUnreached with a reason:\n  %s",
			plan.ExitCodePlan, strings.Join(unlisted, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("planGuardUnreached has entries that now plan or no longer exist; remove them:\n  %s",
			strings.Join(stale, "\n  "))
	}
	for path, reason := range planGuardUnreached {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("planGuardUnreached[%q] needs a reason", path)
		}
	}
}
