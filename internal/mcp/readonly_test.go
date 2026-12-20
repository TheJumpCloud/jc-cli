package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// apiRequest is one request the fake JumpCloud API received.
type apiRequest struct{ Method, Path string }

// fakeAPI is a JumpCloud API stand-in that records every request.
type fakeAPI struct {
	mu   sync.Mutex
	reqs []apiRequest
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, apiRequest{r.Method, r.URL.Path})
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	// isActive and isPam get Password Vault and Privileged Access tools past their
	// activation check, so they reach their real endpoints in these tests.
	_, _ = w.Write([]byte(`{"id":"000000000000000000000001","results":[],"totalCount":0,"isActive":true,"isPam":true,"isPwm":true}`))
}

func (f *fakeAPI) take() []apiRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.reqs
	f.reqs = nil
	return out
}

// minimalArgs builds the smallest arguments that satisfy a tool's input
// schema: every required property, plus execute=true where the tool has one.
func minimalArgs(schema any) map[string]any {
	raw, _ := json.Marshal(schema)
	var sc jsonschema.Schema
	_ = json.Unmarshal(raw, &sc)
	args := map[string]any{}
	for name := range sc.Properties {
		if name == "execute" {
			args[name] = true
		}
	}
	for _, name := range sc.Required {
		if name != "execute" {
			args[name] = sampleValue(sc.Properties[name])
		}
	}
	return args
}

func sampleValue(p *jsonschema.Schema) any {
	if p == nil {
		return "test"
	}
	if len(p.Enum) > 0 {
		return p.Enum[0]
	}
	typ := p.Type
	if typ == "" && len(p.Types) > 0 {
		typ = p.Types[0]
	}
	switch typ {
	case "integer", "number":
		return 1
	case "boolean":
		return true
	case "array":
		return []any{}
	case "object":
		return map[string]any{}
	default:
		return "000000000000000000000001"
	}
}

// readPostEndpoints are the only non-GET requests a read-only server may send:
// POST endpoints that query and change nothing. Everything else that is not a
// GET is a write. Add an entry here only for a query, with the reason.
var readPostEndpoints = map[string]string{
	// Search tools: the search API takes its filter in a POST body.
	"POST /api/search/systems":        "search by body",
	"POST /api/search/systemusers":    "search by body",
	"POST /api/search/commands":       "search by body",
	"POST /api/search/commandresults": "search by body",
	// Directory Insights queries are POSTs with a query body.
	"POST /insights/directory/v1/events":          "Directory Insights query",
	"POST /insights/directory/v1/events/count":    "Directory Insights count",
	"POST /insights/directory/v1/events/interval": "Directory Insights histogram",
	// Asks the SIEM data-export API to test the connection; changes nothing.
	"POST /data-export/v2/siem/connection-test": "SIEM connection test",
	// Identity Risk factors timeline: a query with the window in the body.
	"POST /api/v2/identityrisk/factors-timeline": "Identity Risk timeline query",
	// Shows what translation rules WOULD produce for a user; stores nothing.
	"POST /api/v2/activedirectories/translation-rules/preview": "AD translation rules preview",
}

// readOnlyViolations builds a server with ReadOnly set, lists its tools and
// calls every listed tool with execute=true and minimal valid arguments against
// a fake API. It returns what is wrong: unclassified tools, and any write
// request outside readPostEndpoints (naming the tool that sent it).
func readOnlyViolations(t *testing.T, extra func(*Server)) (listed []string, violations []string) {
	t.Helper()
	setupTest(t)
	api := &fakeAPI{}
	ts := httptest.NewServer(api)
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	server, cs := connectTestServer(t, Options{ReadOnly: true, RateLimit: 1000000})
	if extra != nil {
		extra(server)
	}
	violations = append(violations, unclassifiedTools(server)...)

	ctx := context.Background()
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		listed = append(listed, tool.Name)
		api.take()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: minimalArgs(tool.InputSchema)})
		// A listed tool that answers with a read-only refusal is a write that
		// was classified as a read: its own handler gate stopped the request,
		// so the API check below would never see it. This is what catches a
		// misclassified gated write tool (most write tools have such a gate).
		if err == nil && res != nil && res.IsError && strings.Contains(callResultText(res), "read-only mode") {
			violations = append(violations, fmt.Sprintf("%s is listed in read-only mode but refuses as a write (classify it in writeTools)", tool.Name))
		}
		for _, r := range api.take() {
			if r.Method == http.MethodGet {
				continue
			}
			if _, ok := readPostEndpoints[r.Method+" "+r.Path]; !ok {
				violations = append(violations, fmt.Sprintf("%s sent %s %s", tool.Name, r.Method, r.Path))
			}
		}
	}
	sort.Strings(listed)
	return listed, violations
}

// unclassifiedTools names registered or hidden tools that are in neither
// readTools nor writeTools: classification fails closed, so a new tool must be
// classified before the build passes.
func unclassifiedTools(s *Server) []string {
	var out []string
	check := func(name string) {
		if !readTools[name] && !writeTools[name] {
			out = append(out, "unclassified tool "+name)
		}
	}
	for _, n := range s.toolNames {
		check(n)
	}
	for n := range s.hiddenWrites {
		check(n)
	}
	sort.Strings(out)
	return out
}

func listToolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	var names []string
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// AC4: no listed tool sends a write to the API in read-only mode.
func TestReadOnly_ListedToolsSendNoWrites(t *testing.T) {
	listed, violations := readOnlyViolations(t, nil)
	if len(violations) > 0 {
		t.Fatalf("read-only violations:\n%s", strings.Join(violations, "\n"))
	}
	if len(listed) == 0 {
		t.Fatal("no tools listed")
	}
}

// AC5: a write tool nobody classified is caught and named.
func TestReadOnly_UnclassifiedWriteToolFailsTheCheck(t *testing.T) {
	_, violations := readOnlyViolations(t, func(s *Server) {
		addTypedTool(s, "zz_extra_write", "A write tool nobody classified.",
			func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
				return textResult("done"), nil, nil
			})
	})
	if !strings.Contains(strings.Join(violations, "\n"), "zz_extra_write") {
		t.Fatalf("violations should name zz_extra_write: %v", violations)
	}
}

// Every tool the server can register is classified exactly once, and the lists
// hold nothing the server does not register.
func TestReadOnly_EveryToolIsClassified(t *testing.T) {
	setupTest(t)
	s := MustNewServer(Options{AuditLogPath: t.TempDir() + "/audit.log"})
	if bad := unclassifiedTools(s); len(bad) > 0 {
		t.Fatalf("classify these in readonly_tools.go:\n%s", strings.Join(bad, "\n"))
	}
	registered := map[string]bool{}
	for _, n := range s.toolNames {
		registered[n] = true
	}
	for n := range readTools {
		if writeTools[n] {
			t.Errorf("%s is in both readTools and writeTools", n)
		}
		if !registered[n] {
			t.Errorf("readTools names %s, which is not registered", n)
		}
	}
	for n := range writeTools {
		if !registered[n] {
			t.Errorf("writeTools names %s, which is not registered", n)
		}
	}
}

// AC1, AC2, AC6.
func TestReadOnly_ToolList(t *testing.T) {
	setupTest(t)
	_, full := connectTestServer(t, Options{})
	_, ro := connectTestServer(t, Options{ReadOnly: true})
	all := listToolNames(t, full)
	got := listToolNames(t, ro)

	var wantRead []string
	for _, n := range all {
		if !writeTools[n] {
			wantRead = append(wantRead, n)
		}
	}
	if strings.Join(got, ",") != strings.Join(wantRead, ",") {
		t.Errorf("read-only list is not exactly the read tools:\n got %v\nwant %v", got, wantRead)
	}
	listed := map[string]bool{}
	for _, n := range got {
		listed[n] = true
	}
	for _, n := range []string{"agent_delete", "agent_suspend", "apple_mdm_device_erase", "apple_mdm_device_lock", "ad_translation_rules_create", "recipe_run"} {
		if listed[n] {
			t.Errorf("%s is listed in read-only mode", n)
		}
		if !strings.Contains(strings.Join(all, ","), n) {
			t.Errorf("%s is missing from the normal list", n)
		}
	}
	if !listed["users_list"] || !listed["recipe_list"] {
		t.Error("read tools must stay listed")
	}
	if len(all) != len(readTools)+len(writeTools) {
		t.Errorf("normal list has %d tools, want %d", len(all), len(readTools)+len(writeTools))
	}
}

// AC3: a hidden write tool called by name is refused, naming the tool, and the
// API sees nothing.
func TestReadOnly_HiddenToolCallIsRefused(t *testing.T) {
	setupTest(t)
	api := &fakeAPI{}
	ts := httptest.NewServer(api)
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	_, cs := connectTestServer(t, Options{ReadOnly: true})
	for _, execute := range []bool{false, true} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "agent_delete",
			Arguments: map[string]any{"agent_id": "000000000000000000000001", "execute": execute},
		})
		if err != nil {
			t.Fatalf("execute=%v: %v", execute, err)
		}
		if !res.IsError {
			t.Fatalf("execute=%v: expected an error result", execute)
		}
		text := getResultText(t, res)
		if !strings.Contains(text, "read-only") || !strings.Contains(text, "agent_delete") {
			t.Errorf("execute=%v: refusal should name the mode and the tool: %s", execute, text)
		}
	}
	if reqs := api.take(); len(reqs) != 0 {
		t.Errorf("API received requests: %v", reqs)
	}
}

// AC7: without read-only a write tool still plans and sends nothing.
func TestReadOnly_OffWriteToolStillPlans(t *testing.T) {
	setupTest(t)
	api := &fakeAPI{}
	ts := httptest.NewServer(api)
	t.Cleanup(ts.Close)
	overrideV2ClientForTest(t, ts.URL)
	_, cs := connectTestServer(t, Options{})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "agent_delete",
		Arguments: map[string]any{"agent_id": "000000000000000000000001"},
	})
	if err != nil || res.IsError {
		t.Fatalf("plan should succeed: %v %v", err, res)
	}
	for _, r := range api.take() {
		if r.Method != http.MethodGet {
			t.Errorf("plan sent %s %s", r.Method, r.Path)
		}
	}
}

// AC9: the recipe runner tells the user runs are disabled.
func TestReadOnly_RecipeRunnerPayloadFlagsReadOnly(t *testing.T) {
	setupTest(t)
	for _, ro := range []bool{false, true} {
		_, cs := connectTestServer(t, Options{ReadOnly: ro})
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "recipe_runner_view"})
		if err != nil || res.IsError {
			t.Fatalf("readOnly=%v: %v %v", ro, err, res)
		}
		var data struct {
			ReadOnly bool `json:"read_only"`
		}
		if err := json.Unmarshal([]byte(getResultText(t, res)), &data); err != nil {
			t.Fatal(err)
		}
		if data.ReadOnly != ro {
			t.Errorf("readOnly=%v: payload read_only=%v", ro, data.ReadOnly)
		}
	}
	if !strings.Contains(recipeRunnerHTML, "read-only mode") {
		t.Error("recipe runner should explain that runs are disabled in read-only mode")
	}
}

// callResultText joins the text content of a tool result.
func callResultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// The per-handler read-only checks are the second line of defence: if every
// write tool were misclassified as a read, read-only mode would list them all,
// and only those checks would stand between a call and the API. Then no tool
// may actually send a write; refusing is the expected outcome.
func TestReadOnly_HandlerGatesHoldIfEveryWriteIsMisclassified(t *testing.T) {
	moved := map[string]bool{}
	for n := range writeTools {
		moved[n] = true
	}
	for n := range moved {
		readTools[n] = true
		delete(writeTools, n)
	}
	t.Cleanup(func() {
		for n := range moved {
			delete(readTools, n)
			writeTools[n] = true
		}
	})
	_, violations := readOnlyViolations(t, nil)
	var sent []string
	for _, v := range violations {
		if strings.Contains(v, " sent ") {
			sent = append(sent, v)
		}
	}
	if len(sent) > 0 {
		t.Fatalf("write tools with no read-only check of their own:\n%s", strings.Join(sent, "\n"))
	}
}

// identity_risk_event_resolve and commands_trigger had no read-only check of
// their own before JCCLI-15 (the misclassification test above found
// commands_trigger; the resolve tool's argument validation hides it from that
// test). Each must refuse on its own if it is ever listed in read-only mode.
func TestReadOnly_PreviouslyUngatedWritesRefuseOnTheirOwn(t *testing.T) {
	cases := map[string]map[string]any{
		"identity_risk_event_resolve": {"object_id": "000000000000000000000001", "status": "resolved", "state": "legitimate", "notes": "x", "execute": true},
		"commands_trigger":            {"trigger_name": "t", "execute": true},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			readTools[name] = true
			delete(writeTools, name)
			t.Cleanup(func() { delete(readTools, name); writeTools[name] = true })

			setupTest(t)
			api := &fakeAPI{}
			ts := httptest.NewServer(api)
			t.Cleanup(ts.Close)
			overrideV1ClientForTest(t, ts.URL)
			overrideV2ClientForTest(t, ts.URL)
			_, cs := connectTestServer(t, Options{ReadOnly: true})
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil {
				t.Fatal(err)
			}
			if !res.IsError || !strings.Contains(callResultText(res), "read-only mode") {
				t.Errorf("want a read-only refusal, got %q", callResultText(res))
			}
			for _, r := range api.take() {
				if r.Method != http.MethodGet {
					t.Errorf("sent %s %s", r.Method, r.Path)
				}
			}
		})
	}
}
