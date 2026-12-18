package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// commands_results used GET /commandresults with a command filter the API
// ignores, so an agent asking about one command received the output of every
// command in the organization. The mock reproduces that endpoint's behaviour
// and the search endpoint's (both probed live 2026-12-18).
func TestMCP_CommandsResults_OnlyThisCommand_DefaultLimit(t *testing.T) {
	setupToolTest(t)

	const cmdID = "aabbccddee112233aabbcc01"
	var results []map[string]any
	for i := range 12 {
		results = append(results, map[string]any{
			"_id": fmt.Sprintf("res%021d", i), "workflowId": cmdID, "system": "aabbccddee112233aabbcc02",
			"requestTime": fmt.Sprintf("2026-02-13T10:00:%02dZ", i),
			"response":    map[string]any{"data": map[string]any{"output": "ok", "exitCode": 0}, "error": ""},
		})
	}
	results = append(results, map[string]any{
		"_id": "other00000000000000000001", "workflowId": "ffffffffffffffffffffffff", "system": "aabbccddee112233aabbcc02",
		"requestTime": "2026-02-13T11:00:00Z",
		"response":    map[string]any{"data": map[string]any{"output": "SECRET OF ANOTHER COMMAND", "exitCode": 0}, "error": ""},
	})

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/commandresults":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results, "totalCount": len(results)})
		case r.Method == http.MethodPost && r.URL.Path == "/api/search/commandresults":
			var body struct {
				Filter []string `json:"filter"`
				Skip   int      `json:"skip"`
				Limit  int      `json:"limit"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			var matching []map[string]any
			for _, res := range results {
				if len(body.Filter) == 1 && body.Filter[0] == "workflowId:$eq:"+res["workflowId"].(string) {
					matching = append(matching, res)
				}
			}
			end := min(body.Skip+body.Limit, len(matching))
			page := []map[string]any{}
			if body.Skip < len(matching) {
				page = matching[body.Skip:end]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": page, "totalCount": len(matching)})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/systems/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"hostname": "SERVER-01"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)

	cs := connectToolTestServer(t, Options{})
	result := callTool(t, cs, "commands_results", map[string]any{"identifier": cmdID})
	text := getResultText(t, result)
	if result.IsError {
		t.Fatalf("unexpected error: %s", text)
	}
	if strings.Contains(text, "SECRET OF ANOTHER COMMAND") {
		t.Fatalf("another command's output reached the agent:\n%s", text)
	}

	var env struct {
		Data     []map[string]any `json:"data"`
		Returned int              `json:"returned"`
		Total    int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(text), &env); err != nil {
		t.Fatalf("result is not the list envelope: %v\n%s", err, text)
	}
	if env.Returned != 10 || env.Total != 12 {
		t.Errorf("want 10 of 12 by default, got %d of %d", env.Returned, env.Total)
	}
	if env.Data[0]["stdout"] != "ok" || env.Data[0]["system"] != "SERVER-01" {
		t.Errorf("results are not normalised like the CLI's: %v", env.Data[0])
	}
}

// Full outputs made commands_results exceed maxResultBytes and fail, so an
// agent could not read even the exit codes. Ten results whose output and
// script body are each 30 KB must come back, capped and marked.
func TestMCP_CommandsResults_CapsLongFields(t *testing.T) {
	setupToolTest(t)

	const cmdID = "aabbccddee112233aabbcc01"
	long := "START" + strings.Repeat("x", 30_000) + "END"
	var results []map[string]any
	for i := range 10 {
		results = append(results, map[string]any{
			"_id": fmt.Sprintf("res%021d", i), "workflowId": cmdID, "system": "aabbccddee112233aabbcc02",
			"command": long, "requestTime": fmt.Sprintf("2026-02-13T10:00:%02dZ", i),
			"response": map[string]any{"data": map[string]any{"output": long, "exitCode": 0}, "error": ""},
		})
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/search/commandresults":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results, "totalCount": len(results)})
		case strings.HasPrefix(r.URL.Path, "/api/systems/"):
			// Not a 404, so it must surface as a warning.
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"forbidden"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)

	cs := connectToolTestServer(t, Options{})
	result := callTool(t, cs, "commands_results", map[string]any{"identifier": cmdID})
	text := getResultText(t, result)
	if result.IsError {
		t.Fatalf("the tool failed instead of capping: %.300s", text)
	}
	var env struct {
		Data     []map[string]any `json:"data"`
		Warnings []string         `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(text), &env); err != nil {
		t.Fatalf("not the envelope: %v", err)
	}
	row := env.Data[0]
	stdout, _ := row["stdout"].(string)
	if !strings.HasPrefix(stdout, "START") || !strings.HasSuffix(stdout, "END") || len(stdout) > 2200 {
		t.Errorf("stdout should keep its start and end within the cap, got %d bytes", len(stdout))
	}
	if row["stdoutTruncated"] != true || row["stdoutBytes"] != float64(len(long)) {
		t.Errorf("truncation not marked: truncated=%v bytes=%v", row["stdoutTruncated"], row["stdoutBytes"])
	}
	if row["commandTruncated"] != true {
		t.Error("the script body was not capped")
	}
	if len(env.Warnings) == 0 || !strings.Contains(env.Warnings[0], "aabbccddee112233aabbcc02") {
		t.Errorf("a failed hostname lookup should be reported as a warning, got %v", env.Warnings)
	}
}

func TestCapCommandResult_KeepsUTF8Whole(t *testing.T) {
	text := strings.Repeat("ä", 50) // 2 bytes each
	raw, _ := json.Marshal(map[string]any{"stdout": text, "exitCode": 0})
	for _, limit := range []int{9, 10, 11, 31} {
		var row map[string]any
		if err := json.Unmarshal(capCommandResult(raw, limit), &row); err != nil {
			t.Fatalf("limit %d: %v", limit, err)
		}
		if s := row["stdout"].(string); strings.ContainsRune(s, '�') {
			t.Errorf("limit %d split a character: %q", limit, s)
		}
	}
	short, _ := json.Marshal(map[string]any{"stdout": "ok"})
	if string(capCommandResult(short, 10)) != string(short) {
		t.Error("a short result was rewritten")
	}
}
