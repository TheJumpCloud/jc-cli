package command

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/search"
)

// ResultsOptions controls ListResults.
type ResultsOptions struct {
	// Limit is the maximum number of results to return; 0 means all.
	Limit int
	// Sort is a result field, prefixed with "-" for descending. Empty, or
	// "-requestTime", keeps the API's order, which is newest first.
	Sort string
	// SkipHostnames leaves `system` as the device ID and makes no device
	// lookups. For callers that will not show `system` (IDs only, quiet,
	// or --fields without it).
	SkipHostnames bool
}

// Results is what ListResults returns.
type Results struct {
	// Data holds the command's results, normalised (see normaliseResult).
	Data []json.RawMessage
	// Total is the number of results the command has, before Limit.
	Total int
	// Warnings are non-fatal problems, such as a device whose hostname could
	// not be read. Callers surface them; the results are still correct.
	Warnings []string
}

// ListResults returns the results of one command.
//
// It reads POST /search/commandresults filtered on workflowId, the field that
// carries the command's ID. It does not use GET /commandresults: that endpoint
// ignores its filter parameter entirely and returns every result in the
// organization — probed live on 2026-12-18 with command:$eq:<id>,
// workflowId:$eq:<id>, name:$eq:<name> and a non-existent ID, all of which
// returned the same full set. The `command` field of a result holds the
// script body, not the ID, so a command-ID filter could never have matched
// anyway. The search endpoint, probed the same day, filters on workflowId,
// reports a correct totalCount, honours skip and limit, rejects a limit over
// 100 with HTTP 400, and returns the full output rather than the ~40-character
// preview the list endpoint gives.
//
// The search endpoint ignores sort (same probe) and returns newest first. Any
// other order is applied here, after reading every result, and Limit after
// that. Reading every result of a fleet-wide command is expensive (full output
// and script body per row), so with a Limit set a sort is refused above
// maxSortedResults results; without a Limit every result is read and shown
// anyway, so the sort costs nothing extra.
func ListResults(ctx context.Context, client *api.V1Client, commandID string, opts ResultsOptions) (*Results, error) {
	if opts.Limit < 0 {
		return nil, fmt.Errorf("limit must not be negative, got %d", opts.Limit)
	}
	field, desc := strings.CutPrefix(opts.Sort, "-")
	if desc && field == "" {
		return nil, fmt.Errorf(`sort needs a field name after "-"`)
	}

	if field == "requestTime" && desc {
		field = "" // the API's own order: no need to read everything
	}

	r := search.Resources["command-results"]
	body := r.Body("", nil, []string{"workflowId:$eq:" + commandID})
	searchLimit := opts.Limit
	var found *api.ListResult
	if field != "" {
		searchLimit = 0 // read all; sort and limit below
		if opts.Limit > 0 {
			// One single-row request to learn the count before reading
			// every result to return a few.
			probe, err := client.Search(ctx, r.Endpoint, body, api.SearchOptions{Limit: 1})
			if err != nil {
				return nil, err
			}
			if probe.TotalCount > maxSortedResults {
				return nil, fmt.Errorf("cannot sort %d results: sorting reads every result of the command, "+
					"which is refused above %d when a limit is set; leave out the sort to get the newest first",
					probe.TotalCount, maxSortedResults)
			}
			if probe.TotalCount == 0 && len(probe.Data) == 0 {
				found = probe
			}
		}
	}
	if found == nil {
		var err error
		found, err = client.Search(ctx, r.Endpoint, body, api.SearchOptions{Limit: searchLimit})
		if err != nil {
			return nil, err
		}
	}

	if len(found.Data) == 0 {
		// No results is only an answer if the command exists. Without this
		// check a mistyped or stale ID reads as "never ran".
		if _, err := client.Get(ctx, "/commands/"+commandID); err != nil {
			var apiErr *api.APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
				return nil, fmt.Errorf("command %s not found", commandID)
			}
			return nil, err
		}
		return &Results{Data: []json.RawMessage{}, Total: 0}, nil
	}

	rows := make([]map[string]json.RawMessage, 0, len(found.Data))
	seen := make(map[string]bool, len(found.Data))
	for _, raw := range found.Data {
		row, err := normaliseResult(raw)
		if err != nil {
			return nil, err
		}
		// Guard against the filter being ignored, the bug this replaces.
		// It runs on every row read, before anything can skip one.
		var wf string
		_ = json.Unmarshal(row["workflowId"], &wf)
		if wf != commandID {
			return nil, fmt.Errorf("command results: the API returned a result of command %q when asked for %q; refusing to show results of another command", wf, commandID)
		}
		// Paging is by offset over a newest-first list, so a result that
		// arrives between two page reads (likely during a fleet-wide run)
		// shifts the next page and repeats a row. Drop repeats.
		var id string
		if json.Unmarshal(row["_id"], &id) == nil && id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		rows = append(rows, row)
	}

	out := &Results{Total: found.TotalCount}
	hosts := newHostnames(ctx, client)
	if opts.SkipHostnames {
		hosts = nil
	}

	if field != "" {
		out.Total = len(rows)
		if field == "system" && hosts != nil {
			// Sort on what is displayed: the hostname. That is one lookup
			// per device, wasted on rows the limit then drops, so with a
			// limit it is refused for many devices.
			if n := distinctDevices(rows); opts.Limit > 0 && n > maxSortHostnames {
				return nil, fmt.Errorf("cannot sort on system: it needs the hostname of each of %d devices, "+
					"which is refused above %d when a limit is set; sort on systemId (the device ID) instead",
					n, maxSortHostnames)
			}
			hosts.apply(rows)
		}
		if err := sortResults(rows, field, desc); err != nil {
			return nil, err
		}
		if opts.Limit > 0 && len(rows) > opts.Limit {
			rows = rows[:opts.Limit]
		}
	}
	// Look up hostnames only for the rows that are returned.
	hosts.apply(rows)
	if hosts != nil {
		out.Warnings = hosts.warnings
	}

	out.Data = make([]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		b, err := json.Marshal(row)
		if err != nil {
			return nil, fmt.Errorf("encoding command result: %w", err)
		}
		out.Data = append(out.Data, b)
	}
	return out, nil
}

// maxSortedResults bounds how many results a sort with a limit may read.
const maxSortedResults = 1000

// maxSortHostnames bounds how many devices a sort on system with a limit may
// look up.
const maxSortHostnames = 100

func distinctDevices(rows []map[string]json.RawMessage) int {
	ids := map[string]bool{}
	for _, row := range rows {
		ids[string(row["systemId"])] = true
	}
	return len(ids)
}

// normaliseResult reshapes a search result into the fields `jc commands
// results` has always shown:
//
//   - stdout: response.data.output, moved rather than copied, because the
//     search endpoint returns the full output and it would otherwise appear
//     twice in JSON output.
//   - stderr: response.error, when a non-empty string; moved too, so the MCP
//     field cap on stderr also bounds the response.
//   - exitCode: response.data.exitCode, lifted only when present. An absent
//     exit code (a run that has not reported) stays absent; it must not turn
//     into 0, which reads as success.
//   - systemId: the device ID. The search endpoint puts the ID in `system`,
//     where the list endpoint put the hostname; `system` is set back to the
//     hostname by hostnames.apply.
func normaliseResult(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var row map[string]json.RawMessage
	if err := json.Unmarshal(raw, &row); err != nil {
		return nil, fmt.Errorf("parsing command result: %w", err)
	}
	if _, has := row["systemId"]; !has {
		if sys, ok := row["system"]; ok {
			row["systemId"] = sys
		}
	}

	respRaw, ok := row["response"]
	if !ok {
		return row, nil
	}
	var resp map[string]json.RawMessage
	if err := json.Unmarshal(respRaw, &resp); err != nil {
		return row, nil // unknown shape: leave it as the API sent it
	}
	var errText string
	if json.Unmarshal(resp["error"], &errText) == nil && errText != "" {
		row["stderr"] = resp["error"]
		delete(resp, "error")
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(resp["data"], &data) == nil && data != nil {
		if output, ok := data["output"]; ok {
			row["stdout"] = output
			delete(data, "output")
		}
		if code, ok := data["exitCode"]; ok && string(code) != "null" {
			row["exitCode"] = code
		}
		if b, err := json.Marshal(data); err == nil {
			resp["data"] = b
		}
	}
	if b, err := json.Marshal(resp); err == nil {
		row["response"] = b
	}
	return row, nil
}

// hostnames resolves device IDs to hostnames, once per device.
type hostnames struct {
	ctx      context.Context
	client   *api.V1Client
	names    map[string]string
	warnings []string
	stopped  bool
}

func newHostnames(ctx context.Context, client *api.V1Client) *hostnames {
	return &hostnames{ctx: ctx, client: client, names: map[string]string{}}
}

// apply sets each row's `system` to the device's hostname. The hostname is a
// display convenience, so a failed lookup degrades instead of failing: a
// deleted device (404) keeps its ID silently, any other error keeps the ID
// and adds a warning.
func (h *hostnames) apply(rows []map[string]json.RawMessage) {
	if h == nil {
		return
	}
	for _, row := range rows {
		if h.stopped {
			return
		}
		var id string
		if json.Unmarshal(row["systemId"], &id) != nil || id == "" {
			continue
		}
		name, seen := h.names[id]
		if !seen {
			name = h.lookup(id)
			h.names[id] = name
		}
		if b, err := json.Marshal(name); err == nil {
			row["system"] = b
		}
	}
}

func (h *hostnames) lookup(id string) string {
	if err := h.ctx.Err(); err != nil {
		// Cancelled: one warning, not one per remaining device.
		h.stopped = true
		h.warnings = append(h.warnings, "hostname lookups stopped: "+err.Error())
		return id
	}
	// Only the two fields used; a full device record is ~3 KB.
	q := url.Values{"fields": {"hostname displayName"}}
	raw, err := h.client.Get(h.ctx, "/systems/"+id+"?"+q.Encode())
	if err != nil {
		var apiErr *api.APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
			h.warnings = append(h.warnings, fmt.Sprintf("could not read the hostname of device %s: %v", id, err))
		}
		return id
	}
	var dev struct {
		Hostname    string `json:"hostname"`
		DisplayName string `json:"displayName"`
	}
	if json.Unmarshal(raw, &dev) == nil {
		if dev.Hostname != "" {
			return dev.Hostname
		}
		if dev.DisplayName != "" {
			return dev.DisplayName
		}
	}
	return id
}

// sortResults sorts rows on field, stably, with _id breaking ties. Values
// group by kind (numbers, then RFC 3339 timestamps, then other strings, then
// anything else) and compare within it: numbers numerically, timestamps as
// times, the rest as text. Grouping keeps the order total when a field mixes
// kinds. Rows without the field, or with null, sort last in either direction.
// A field no row has is an error rather than a sort that silently does nothing.
func sortResults(rows []map[string]json.RawMessage, field string, desc bool) error {
	value := func(row map[string]json.RawMessage) (json.RawMessage, bool) {
		v, ok := row[field]
		return v, ok && string(v) != "null"
	}
	present := false
	for _, row := range rows {
		if _, ok := value(row); ok {
			present = true
			break
		}
	}
	if !present && len(rows) > 0 {
		return fmt.Errorf("cannot sort on %q: no result has that field", field)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		a, aok := value(rows[i])
		b, bok := value(rows[j])
		if aok != bok {
			return aok // present before missing
		}
		if c := compareJSON(a, b); aok && c != 0 {
			if desc {
				return c > 0
			}
			return c < 0
		}
		return string(rows[i]["_id"]) < string(rows[j]["_id"])
	})
	return nil
}

func compareJSON(a, b json.RawMessage) int {
	x, y := sortKeyOf(a), sortKeyOf(b)
	if x.kind != y.kind {
		return cmp.Compare(x.kind, y.kind)
	}
	switch x.kind {
	case kindNumber:
		return cmp.Compare(x.num, y.num)
	case kindTime:
		return x.t.Compare(y.t)
	}
	return strings.Compare(x.text, y.text)
}

const (
	kindNumber = iota
	kindTime
	kindString
	kindOther
)

type sortKey struct {
	kind int
	num  float64
	t    time.Time
	text string
}

func sortKeyOf(v json.RawMessage) sortKey {
	if n, err := strconv.ParseFloat(string(v), 64); err == nil {
		return sortKey{kind: kindNumber, num: n}
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return sortKey{kind: kindTime, t: t}
		}
		return sortKey{kind: kindString, text: s}
	}
	return sortKey{kind: kindOther, text: string(v)}
}
