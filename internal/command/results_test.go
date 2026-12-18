package command

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
)

const (
	resCmdID   = "aaa111aaa111aaa111aaa111"
	otherCmdID = "fff999fff999fff999fff999"
)

// resultsServer mimics the two endpoints as probed live on 2026-12-18:
// GET /commandresults ignores its filter and returns everything, while
// POST /search/commandresults filters on workflowId, pages with skip/limit
// and rejects a limit over 100.
type resultsServer struct {
	*httptest.Server
	results  []map[string]any
	devices  map[string]int    // device ID → HTTP status (200 serves a hostname)
	names    map[string]string // device ID → hostname; default "host-" + first 4 chars
	commands map[string]bool

	mu     sync.Mutex
	reqs   []string
	limits []int // the limit of each search request, in order
}

func (s *resultsServer) searchLimits() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int(nil), s.limits...)
}

func (s *resultsServer) lookups() int {
	n := 0
	for _, r := range s.seen() {
		if strings.HasPrefix(r, "GET /systems/") {
			n++
		}
	}
	return n
}

func (s *resultsServer) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reqs...)
}

func startResultsServer(t *testing.T, results []map[string]any) *resultsServer {
	t.Helper()
	s := &resultsServer{results: results, devices: map[string]int{}, names: map[string]string{},
		commands: map[string]bool{resCmdID: true}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		req := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			req += "?" + r.URL.RawQuery
		}
		s.reqs = append(s.reqs, req)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/commandresults":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": s.results, "totalCount": len(s.results)})
		case r.Method == http.MethodPost && r.URL.Path == "/search/commandresults":
			var body struct {
				Filter []string `json:"filter"`
				Skip   int      `json:"skip"`
				Limit  int      `json:"limit"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			s.mu.Lock()
			s.limits = append(s.limits, body.Limit)
			s.mu.Unlock()
			if body.Limit > 100 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"message":"Bad Request: request parameter \"limit\" exceeds maximum value of 100"}`))
				return
			}
			filtered := s.results
			for _, f := range body.Filter {
				if id, ok := strings.CutPrefix(f, "workflowId:$eq:"); ok {
					filtered = nil
					for _, res := range s.results {
						if res["workflowId"] == id {
							filtered = append(filtered, res)
						}
					}
				}
			}
			end := min(body.Skip+body.Limit, len(filtered))
			page := []map[string]any{}
			if body.Skip < len(filtered) {
				page = filtered[body.Skip:end]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": page, "totalCount": len(filtered)})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/systems/"):
			id := strings.TrimPrefix(r.URL.Path, "/systems/")
			status, ok := s.devices[id]
			if !ok {
				status = http.StatusOK
			}
			if status != http.StatusOK {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"nope"}`))
				return
			}
			name, ok := s.names[id]
			if !ok {
				name = "host-" + id[:4]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"_id": id, "hostname": name})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/commands/"):
			if !s.commands[strings.TrimPrefix(r.URL.Path, "/commands/")] {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"Not Found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"_id": resCmdID})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *resultsServer) client() *api.V1Client {
	c := api.NewV1ClientWithKey("test-key-1234")
	c.BaseURL = s.URL
	return c
}

// result builds a record in the live search shape.
func result(n int, workflowID, device, requestTime string, response map[string]any) map[string]any {
	return map[string]any{
		"_id":         fmt.Sprintf("res%021d", n),
		"workflowId":  workflowID,
		"command":     "echo the script body, not the id",
		"system":      device,
		"requestTime": requestTime,
		"response":    response,
	}
}

func ok(output string, code int) map[string]any {
	return map[string]any{"data": map[string]any{"output": output, "exitCode": code}, "error": ""}
}

func decode(t *testing.T, rows []json.RawMessage) []map[string]any {
	t.Helper()
	out := make([]map[string]any, len(rows))
	for i, raw := range rows {
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			t.Fatalf("row %d is not JSON: %v", i, err)
		}
	}
	return out
}

func TestListResults_OnlyThisCommand(t *testing.T) {
	srv := startResultsServer(t, []map[string]any{
		result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("mine", 0)),
		result(2, otherCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("SECRET OF ANOTHER COMMAND", 0)),
	})
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	if len(got.Data) != 1 || got.Total != 1 {
		t.Fatalf("want 1 result of 1, got %d of %d", len(got.Data), got.Total)
	}
	if strings.Contains(string(got.Data[0]), "SECRET") {
		t.Error("another command's output leaked into the results")
	}
	for _, r := range srv.seen() {
		if r == "GET /commandresults" {
			t.Error("GET /commandresults ignores its filter and must not be used")
		}
	}
}

func TestListResults_ReadsEveryPage(t *testing.T) {
	var rows []map[string]any
	for i := range 250 {
		rows = append(rows, result(i, resCmdID, "ddd444ddd444ddd444ddd444",
			fmt.Sprintf("2026-02-13T10:%02d:%02dZ", i/60, i%60), ok("x", 0)))
	}
	srv := startResultsServer(t, rows)

	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	if len(got.Data) != 250 || got.Total != 250 {
		t.Errorf("want all 250 results, got %d (total %d)", len(got.Data), got.Total)
	}
	seen := map[string]bool{}
	for _, r := range decode(t, got.Data) {
		id := r["_id"].(string)
		if seen[id] {
			t.Fatalf("result %s returned twice", id)
		}
		seen[id] = true
	}
}

func TestListResults_Normalises(t *testing.T) {
	srv := startResultsServer(t, []map[string]any{
		result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("full output", 0)),
		result(2, resCmdID, "eee555eee555eee555eee555", "2026-02-13T11:00:00Z",
			map[string]any{"data": map[string]any{"output": "", "exitCode": 1}, "error": "permission denied"}),
		// A run that has not reported: no exit code at all.
		result(3, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T12:00:00Z",
			map[string]any{"data": map[string]any{}, "error": ""}),
	})
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Sort: "requestTime"})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	rows := decode(t, got.Data)

	if rows[0]["stdout"] != "full output" {
		t.Errorf("stdout = %v, want the full output", rows[0]["stdout"])
	}
	if data := rows[0]["response"].(map[string]any)["data"].(map[string]any); data["output"] != nil {
		t.Error("the output was copied rather than moved, so JSON output carries it twice")
	}
	if rows[0]["exitCode"] != float64(0) || rows[1]["exitCode"] != float64(1) {
		t.Errorf("exitCode not lifted: %v, %v", rows[0]["exitCode"], rows[1]["exitCode"])
	}
	if _, present := rows[2]["exitCode"]; present {
		t.Error("a run with no exit code got one; an invented 0 reads as success")
	}
	if rows[1]["stderr"] != "permission denied" {
		t.Errorf("stderr = %v", rows[1]["stderr"])
	}
	if _, present := rows[1]["response"].(map[string]any)["error"]; present {
		t.Error("the error was copied rather than moved, so JSON output carries it twice and the MCP cap misses it")
	}
	if _, present := rows[0]["stderr"]; present {
		t.Error("an empty error became a stderr field")
	}
	if rows[0]["systemId"] != "ddd444ddd444ddd444ddd444" || rows[0]["system"] != "host-ddd4" {
		t.Errorf("system/systemId = %v/%v, want hostname/ID", rows[0]["system"], rows[0]["systemId"])
	}
}

func TestListResults_SortThenLimit(t *testing.T) {
	srv := startResultsServer(t, []map[string]any{
		result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("a", 2)),
		result(2, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T12:00:00Z", ok("b", 10)),
		result(3, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T11:00:00Z", ok("c", 0)),
	})
	c := srv.client()
	ctx := context.Background()

	oldest, err := ListResults(ctx, c, resCmdID, ResultsOptions{Sort: "requestTime", Limit: 2})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	rows := decode(t, oldest.Data)
	if len(rows) != 2 || rows[0]["stdout"] != "a" || rows[1]["stdout"] != "c" {
		t.Errorf("want the oldest two (a, c), got %v", rows)
	}
	if oldest.Total != 3 {
		t.Errorf("total = %d, want 3 (before the limit)", oldest.Total)
	}

	// Numeric, not textual: as text "10" sorts before "2".
	byCode, err := ListResults(ctx, c, resCmdID, ResultsOptions{Sort: "exitCode"})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	var codes []float64
	for _, r := range decode(t, byCode.Data) {
		codes = append(codes, r["exitCode"].(float64))
	}
	if fmt.Sprint(codes) != "[0 2 10]" {
		t.Errorf("exit codes sorted as %v, want [0 2 10]", codes)
	}

	if _, err := ListResults(ctx, c, resCmdID, ResultsOptions{Sort: "noSuchField"}); err == nil {
		t.Error("sorting on a field no result has succeeded silently")
	}
}

func TestListResults_RefusesAnotherCommandsResults(t *testing.T) {
	// A server that ignores the filter, as GET /commandresults does.
	srv := startResultsServer(t, nil)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results":    []any{result(1, otherCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("x", 0))},
			"totalCount": 1,
		})
	})
	_, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{})
	if err == nil || !strings.Contains(err.Error(), "another command") {
		t.Errorf("want a refusal, got %v", err)
	}
}

// The guard sees every row read, including one whose _id repeats an
// earlier row's, so dropping repeats cannot skip it.
func TestListResults_GuardRunsBeforeRepeatsAreDropped(t *testing.T) {
	mine := result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("mine", 0))
	other := result(1, otherCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("SECRET", 0))
	srv := startResultsServer(t, nil)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{mine, other}, "totalCount": 2})
	})
	if _, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{}); err == nil ||
		!strings.Contains(err.Error(), "another command") {
		t.Errorf("want a refusal, got %v", err)
	}
}

func TestListResults_NoResults(t *testing.T) {
	srv := startResultsServer(t, nil)
	c := srv.client()

	got, err := ListResults(context.Background(), c, resCmdID, ResultsOptions{})
	if err != nil || len(got.Data) != 0 {
		t.Errorf("an existing command with no runs: want empty, got %v, %v", got, err)
	}

	// An unknown ID must not read as "never ran".
	if _, err := ListResults(context.Background(), c, "bbb222bbb222bbb222bbb222", ResultsOptions{}); err == nil ||
		!strings.Contains(err.Error(), "not found") {
		t.Errorf("unknown command: want a not-found error, got %v", err)
	}
}

func TestListResults_HostnameLookup(t *testing.T) {
	srv := startResultsServer(t, []map[string]any{
		result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("a", 0)),
		result(2, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T11:00:00Z", ok("b", 0)),
		result(3, resCmdID, "eee555eee555eee555eee555", "2026-02-13T12:00:00Z", ok("c", 0)),
		result(4, resCmdID, "fff666fff666fff666fff666", "2026-02-13T13:00:00Z", ok("d", 0)),
	})
	srv.devices["eee555eee555eee555eee555"] = http.StatusNotFound  // deleted device
	srv.devices["fff666fff666fff666fff666"] = http.StatusForbidden // any other failure
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Sort: "requestTime"})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	rows := decode(t, got.Data)
	if rows[2]["system"] != "eee555eee555eee555eee555" || rows[3]["system"] != "fff666fff666fff666fff666" {
		t.Errorf("a failed lookup should keep the device ID, got %v / %v", rows[2]["system"], rows[3]["system"])
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "fff666") {
		t.Errorf("want one warning for the 403 and none for the deleted device, got %v", got.Warnings)
	}
	lookups := 0
	for _, r := range srv.seen() {
		if strings.HasPrefix(r, "GET /systems/ddd444") {
			lookups++
		}
	}
	if lookups != 1 {
		t.Errorf("device ddd444 was looked up %d times; once is enough", lookups)
	}
}

// Hostnames are looked up only for the rows returned, not for every row read.
func TestListResults_HostnamesOnlyForReturnedRows(t *testing.T) {
	var rows []map[string]any
	for i := range 20 {
		rows = append(rows, result(i, resCmdID, fmt.Sprintf("d%023d", i),
			fmt.Sprintf("2026-02-13T10:00:%02dZ", i), ok("x", 0)))
	}
	srv := startResultsServer(t, rows)
	if _, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Sort: "requestTime", Limit: 3}); err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	if lookups := srv.lookups(); lookups != 3 {
		t.Errorf("%d hostname lookups for 3 returned rows", lookups)
	}
}

func TestListResults_RejectsBadOptions(t *testing.T) {
	srv := startResultsServer(t, nil)
	for _, opts := range []ResultsOptions{{Limit: -1}, {Sort: "-"}} {
		if _, err := ListResults(context.Background(), srv.client(), resCmdID, opts); err == nil {
			t.Errorf("%+v was accepted", opts)
		}
	}
}

// The search endpoint's skip paging can repeat a row when a result arrives
// between page reads; a repeated _id is returned once.
func TestListResults_DropsRepeatedRows(t *testing.T) {
	r := result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("a", 0))
	srv := startResultsServer(t, []map[string]any{r, r})
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	if len(got.Data) != 1 {
		t.Errorf("a repeated row was returned %d times", len(got.Data))
	}
}

func TestListResults_NullExitCodeStaysAbsent(t *testing.T) {
	srv := startResultsServer(t, []map[string]any{
		result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z",
			map[string]any{"data": map[string]any{"output": "", "exitCode": nil}, "error": ""}),
	})
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	if _, present := decode(t, got.Data)[0]["exitCode"]; present {
		t.Error("a null exit code became a top-level exitCode")
	}
}

// Records without `response`, or with a non-object `data`, pass through.
func TestListResults_OddShapes(t *testing.T) {
	noResp := result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", nil)
	delete(noResp, "response")
	oddData := result(2, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T11:00:00Z",
		map[string]any{"data": "pending", "error": ""})
	srv := startResultsServer(t, []map[string]any{noResp, oddData})
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Sort: "requestTime"})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	rows := decode(t, got.Data)
	if len(rows) != 2 {
		t.Fatalf("want both rows, got %d", len(rows))
	}
	if _, present := rows[0]["stdout"]; present {
		t.Error("a result with no response grew a stdout")
	}
	if rows[1]["response"].(map[string]any)["data"] != "pending" {
		t.Errorf("a non-object data was rewritten: %v", rows[1]["response"])
	}
}

// If a record already carries systemId (the list endpoint's shape), it is
// the device ID and must not be replaced by `system`.
func TestListResults_KeepsExistingSystemID(t *testing.T) {
	r := result(1, resCmdID, "some-hostname", "2026-02-13T10:00:00Z", ok("a", 0))
	r["systemId"] = "ddd444ddd444ddd444ddd444"
	srv := startResultsServer(t, []map[string]any{r})
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	row := decode(t, got.Data)[0]
	if row["systemId"] != "ddd444ddd444ddd444ddd444" || row["system"] != "host-ddd4" {
		t.Errorf("systemId/system = %v/%v", row["systemId"], row["system"])
	}
}

func TestListResults_SortEdgeCases(t *testing.T) {
	ctx := context.Background()

	// Timestamps compare as times: as text, ".5Z" sorts before "Z", and an
	// offset hides the real order.
	srv := startResultsServer(t, []map[string]any{
		result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00.5Z", ok("half-second", 0)),
		result(2, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("on-the-second", 0)),
		result(3, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:30:00+01:00", ok("earliest", 0)),
	})
	got, err := ListResults(ctx, srv.client(), resCmdID, ResultsOptions{Sort: "requestTime"})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	var order []any
	for _, r := range decode(t, got.Data) {
		order = append(order, r["stdout"])
	}
	if fmt.Sprint(order) != "[earliest on-the-second half-second]" {
		t.Errorf("requestTime order %v", order)
	}

	// Rows without the field, or with null, sort last in both directions;
	// ties fall back to _id.
	missing := result(4, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("m", 0))
	missing["responseTime"] = nil
	delete(missing, "responseTime")
	tieA := result(5, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("tieA", 0))
	tieB := result(6, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("tieB", 0))
	tieA["responseTime"], tieB["responseTime"] = "2026-02-13T10:00:05Z", "2026-02-13T10:00:05Z"
	null := result(7, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("n", 0))
	null["responseTime"] = nil
	srv2 := startResultsServer(t, []map[string]any{null, tieB, missing, tieA})
	for _, sortField := range []string{"responseTime", "-responseTime"} {
		got, err := ListResults(ctx, srv2.client(), resCmdID, ResultsOptions{Sort: sortField})
		if err != nil {
			t.Fatalf("ListResults: %v", err)
		}
		var order []any
		for _, r := range decode(t, got.Data) {
			order = append(order, r["stdout"])
		}
		if fmt.Sprint(order) != "[tieA tieB m n]" {
			t.Errorf("sort %s: order %v, want [tieA tieB m n]", sortField, order)
		}
	}

	// Sorting on system orders by the hostname that is displayed, not by
	// the device ID: here the two orders are opposite.
	srv3 := startResultsServer(t, []map[string]any{
		result(7, resCmdID, "aaa000aaa000aaa000aaa000", "2026-02-13T10:00:00Z", ok("first-id", 0)),
		result(8, resCmdID, "zzz000zzz000zzz000zzz000", "2026-02-13T10:00:00Z", ok("last-id", 0)),
	})
	srv3.names["aaa000aaa000aaa000aaa000"] = "zulu-mbp"
	srv3.names["zzz000zzz000zzz000zzz000"] = "alpha-mbp"
	got3, err := ListResults(ctx, srv3.client(), resCmdID, ResultsOptions{Sort: "system"})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	rows := decode(t, got3.Data)
	if rows[0]["system"] != "alpha-mbp" || rows[1]["system"] != "zulu-mbp" {
		t.Errorf("sort on system did not use hostnames: %v, %v", rows[0]["system"], rows[1]["system"])
	}
}

// Without a sort the server's order and limit are used as they are; the
// total is the command's, not the page's.
func TestListResults_DefaultOrderAndLimit(t *testing.T) {
	var rows []map[string]any
	for i := range 5 {
		rows = append(rows, result(i, resCmdID, "ddd444ddd444ddd444ddd444",
			fmt.Sprintf("2026-02-13T10:00:0%dZ", 9-i), ok(fmt.Sprint(i), 0)))
	}
	srv := startResultsServer(t, rows)
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Limit: 2})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	r := decode(t, got.Data)
	if len(r) != 2 || r[0]["stdout"] != "0" || r[1]["stdout"] != "1" || got.Total != 5 {
		t.Errorf("want the server's first 2 of 5, got %v (total %d)", r, got.Total)
	}
}

func TestListResults_HostnameLookupCost(t *testing.T) {
	r := result(1, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("a", 0))
	srv := startResultsServer(t, []map[string]any{r})
	if _, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{}); err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	var lookup string
	for _, req := range srv.seen() {
		if strings.HasPrefix(req, "GET /systems/") {
			lookup = req
		}
	}
	if !strings.Contains(lookup, "fields=hostname") {
		t.Errorf("the device lookup should ask for the hostname only, got %q", lookup)
	}

	srv2 := startResultsServer(t, []map[string]any{r})
	got, err := ListResults(context.Background(), srv2.client(), resCmdID, ResultsOptions{SkipHostnames: true})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	for _, req := range srv2.seen() {
		if strings.HasPrefix(req, "GET /systems/") {
			t.Errorf("SkipHostnames still looked up a device: %s", req)
		}
	}
	if decode(t, got.Data)[0]["system"] != "ddd444ddd444ddd444ddd444" {
		t.Error("with SkipHostnames, system should stay the device ID")
	}
}

// "-requestTime" is the API's own order: it is not a client-side sort, so
// it reads only the rows it returns.
func TestListResults_NewestFirstReadsOnlyTheLimit(t *testing.T) {
	var rows []map[string]any
	for i := range 250 {
		rows = append(rows, result(i, resCmdID, "ddd444ddd444ddd444ddd444",
			fmt.Sprintf("2026-02-13T10:%02d:%02dZ", 59-i/60, 59-i%60), ok(fmt.Sprint(i), 0)))
	}
	srv := startResultsServer(t, rows)
	got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Sort: "-requestTime", Limit: 5})
	if err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	if fmt.Sprint(srv.searchLimits()) != "[5]" {
		t.Errorf("search requests with limits %v, want one with limit 5", srv.searchLimits())
	}
	if r := decode(t, got.Data); len(r) != 5 || r[0]["stdout"] != "0" || got.Total != 250 {
		t.Errorf("want the server's first 5 of 250, got %d rows (total %d)", len(r), got.Total)
	}

	// Without a limit there is nothing to save: no count probe.
	srv2 := startResultsServer(t, rows)
	if _, err := ListResults(context.Background(), srv2.client(), resCmdID, ResultsOptions{Sort: "-requestTime"}); err != nil {
		t.Fatalf("ListResults: %v", err)
	}
	for _, l := range srv2.searchLimits() {
		if l == 1 {
			t.Errorf("a count probe was made without a limit: %v", srv2.searchLimits())
		}
	}
}

// A sort reads every result, so with a limit it is refused above
// maxSortedResults, after one single-row request and before any full read.
func TestListResults_SortedReadIsCapped(t *testing.T) {
	ctx := context.Background()
	rowsN := func(n int) []map[string]any {
		var rows []map[string]any
		for i := range n {
			rows = append(rows, result(i, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok("x", i%3)))
		}
		return rows
	}

	over := startResultsServer(t, rowsN(maxSortedResults+1))
	_, err := ListResults(ctx, over.client(), resCmdID, ResultsOptions{Sort: "exitCode", Limit: 5})
	if err == nil || !strings.Contains(err.Error(), "cannot sort 1001 results") {
		t.Errorf("want a refusal, got %v", err)
	}
	if fmt.Sprint(over.searchLimits()) != "[1]" {
		t.Errorf("search requests with limits %v, want only the single-row probe", over.searchLimits())
	}

	at := startResultsServer(t, rowsN(maxSortedResults))
	got, err := ListResults(ctx, at.client(), resCmdID, ResultsOptions{Sort: "exitCode", Limit: 5})
	if err != nil {
		t.Fatalf("a sort over exactly %d results was refused: %v", maxSortedResults, err)
	}
	if len(got.Data) != 5 || got.Total != maxSortedResults {
		t.Errorf("got %d rows of %d", len(got.Data), got.Total)
	}
	if l := at.searchLimits(); len(l) == 0 || l[0] != 1 {
		t.Errorf("the first search request should be the single-row probe, got limits %v", l)
	}

	// Without a limit every result is read and shown anyway: no cap.
	if _, err := ListResults(ctx, over.client(), resCmdID, ResultsOptions{Sort: "exitCode"}); err != nil {
		t.Errorf("a sort without a limit was refused: %v", err)
	}
}

// Sorting on system looks up every device's hostname, so with a limit it is
// refused above maxSortHostnames devices, before any lookup.
func TestListResults_SystemSortIsCapped(t *testing.T) {
	ctx := context.Background()
	var many []map[string]any
	for i := range maxSortHostnames + 1 {
		many = append(many, result(i, resCmdID, fmt.Sprintf("d%023d", i), "2026-02-13T10:00:00Z", ok("x", 0)))
	}

	srv := startResultsServer(t, many)
	_, err := ListResults(ctx, srv.client(), resCmdID, ResultsOptions{Sort: "system", Limit: 5})
	if err == nil || !strings.Contains(err.Error(), "systemId") {
		t.Errorf("want a refusal naming systemId, got %v", err)
	}
	if n := srv.lookups(); n != 0 {
		t.Errorf("%d device lookups before refusing", n)
	}

	// systemId, the suggested alternative, needs lookups only for the rows
	// returned.
	srvID := startResultsServer(t, many)
	if _, err := ListResults(ctx, srvID.client(), resCmdID, ResultsOptions{Sort: "systemId", Limit: 5}); err != nil {
		t.Errorf("sort on systemId was refused: %v", err)
	}
	if n := srvID.lookups(); n != 5 {
		t.Errorf("sort on systemId with limit 5: %d device lookups, want 5", n)
	}

	// systemId, or system with hostnames skipped, sorts on IDs: no lookups.
	for _, opts := range []ResultsOptions{
		{Sort: "systemId", Limit: 5, SkipHostnames: true},
		{Sort: "system", Limit: 5, SkipHostnames: true},
	} {
		srv := startResultsServer(t, many)
		if _, err := ListResults(ctx, srv.client(), resCmdID, opts); err != nil {
			t.Errorf("%+v: %v", opts, err)
		}
		if n := srv.lookups(); n != 0 {
			t.Errorf("%+v: %d device lookups", opts, n)
		}
	}

	// Without a limit every row is shown, so every hostname is used.
	if _, err := ListResults(ctx, startResultsServer(t, many).client(), resCmdID, ResultsOptions{Sort: "system"}); err != nil {
		t.Errorf("sort on system without a limit was refused: %v", err)
	}

	// Many rows on few devices are fine.
	var few []map[string]any
	for i := range 150 {
		few = append(few, result(i, resCmdID, fmt.Sprintf("d%023d", i%3), "2026-02-13T10:00:00Z", ok("x", 0)))
	}
	srv2 := startResultsServer(t, few)
	if _, err := ListResults(ctx, srv2.client(), resCmdID, ResultsOptions{Sort: "system", Limit: 5}); err != nil {
		t.Errorf("150 rows on 3 devices was refused: %v", err)
	}
	if n := srv2.lookups(); n != 3 {
		t.Errorf("%d device lookups for 3 devices", n)
	}
}

// A field mixing kinds sorts in a total order: numbers, then timestamps,
// then other strings. Comparing timestamps as times but other strings as
// text would not be transitive.
func TestListResults_SortMixedKinds(t *testing.T) {
	values := []any{"zz", 10, "2026-02-13T10:00:00Z", "2026-02-13T09:00:00Z", 2, "10:00 earlier text"}
	var rows []map[string]any
	for i, v := range values {
		r := result(i, resCmdID, "ddd444ddd444ddd444ddd444", "2026-02-13T10:00:00Z", ok(fmt.Sprint(v), 0))
		r["tag"] = v
		rows = append(rows, r)
	}
	srv := startResultsServer(t, rows)
	for _, sortField := range []string{"tag", "-tag"} {
		got, err := ListResults(context.Background(), srv.client(), resCmdID, ResultsOptions{Sort: sortField})
		if err != nil {
			t.Fatalf("ListResults: %v", err)
		}
		var order []string
		for _, r := range decode(t, got.Data) {
			order = append(order, r["stdout"].(string))
		}
		want := "[2 10 2026-02-13T09:00:00Z 2026-02-13T10:00:00Z 10:00 earlier text zz]"
		if sortField == "-tag" {
			want = "[zz 10:00 earlier text 2026-02-13T10:00:00Z 2026-02-13T09:00:00Z 10 2]"
		}
		if fmt.Sprint(order) != want {
			t.Errorf("sort %s: %v, want %v", sortField, order, want)
		}
	}
}
