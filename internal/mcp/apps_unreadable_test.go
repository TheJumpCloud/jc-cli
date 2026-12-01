package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Records the API returns in a shape jc cannot read must be disclosed, not
// dropped (docs/solutions/conventions/absent-data-is-not-evidence-2026-09-21.md).
// Fixtures change one field's type, like a real API drift would.

func hasWarning(warnings []string, parts ...string) bool {
	for _, w := range warnings {
		ok := true
		for _, p := range parts {
			if !strings.Contains(w, p) {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestAggregateUserStats_UnreadableRecord(t *testing.T) {
	raws := rawRecords(t, []map[string]any{
		{"username": "alice", "activated": true, "totp_enabled": true},
		{"username": "bob", "suspended": "yes"},
	})
	s, unreadable := aggregateUserStats(raws)
	if unreadable != 1 || s.Unreadable != 1 {
		t.Errorf("unreadable = %d / %d, want 1", unreadable, s.Unreadable)
	}
	if s.Unavailable {
		t.Error("one readable record: section must not be unavailable")
	}

	all := rawRecords(t, []map[string]any{{"suspended": "yes"}, {"suspended": "no"}})
	s, unreadable = aggregateUserStats(all)
	if unreadable != 2 || !s.Unavailable {
		t.Errorf("all unreadable: unreadable=%d unavailable=%v, want 2/true", unreadable, s.Unavailable)
	}
}

func TestAggregateDeviceStats_UnreadableRecord(t *testing.T) {
	now := time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)
	raws := rawRecords(t, []map[string]any{
		{"os": "Mac OS X", "lastContact": "2026-03-31T11:30:00Z"},
		{"os": 7},
	})
	s, unreadable := aggregateDeviceStats(raws, now)
	if unreadable != 1 || s.Unreadable != 1 || s.Unavailable {
		t.Errorf("unreadable=%d s=%+v", unreadable, s)
	}
	s, _ = aggregateDeviceStats(rawRecords(t, []map[string]any{{"os": 7}}), now)
	if !s.Unavailable {
		t.Error("all unreadable: want unavailable")
	}
}

func TestAggregateCompliance_UnreadableRecords(t *testing.T) {
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	mfa, pwd, n := aggregateUserCompliance(rawRecords(t, []map[string]any{
		{"_id": "u1", "activated": true, "totp_enabled": true},
		{"_id": "u2", "activated": "yes"},
	}), now)
	if n != 1 || mfa.Unreadable != 1 || pwd.Unreadable != 1 {
		t.Errorf("user compliance unreadable = %d, mfa=%d pwd=%d", n, mfa.Unreadable, pwd.Unreadable)
	}

	fde, n := aggregateDeviceCompliance(rawRecords(t, []map[string]any{
		{"_id": "d1", "os": "Mac OS X", "fde": map[string]any{"active": true}},
		{"_id": "d2", "fde": "on"},
	}))
	if n != 1 || fde.Unreadable != 1 {
		t.Errorf("device compliance unreadable = %d / %d", n, fde.Unreadable)
	}

	admins, n := aggregateAdmins(rawRecords(t, []map[string]any{
		{"_id": "a1", "email": "a@x.com", "enableMultiFactor": true},
		{"_id": "a2", "enableMultiFactor": "yes"},
	}))
	if n != 1 || admins.Unreadable != 1 || len(admins.List) != 1 {
		t.Errorf("admins unreadable = %d / %d, list=%d", n, admins.Unreadable, len(admins.List))
	}
}

func TestFetchComplianceData_UnreadableRecordsWarn(t *testing.T) {
	setupToolTest(t)
	origNow := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFunc = origNow })

	users := []map[string]any{
		{"_id": "u1", "activated": true, "totp_enabled": true},
		{"_id": "u2", "activated": "yes"},
	}
	devices := []map[string]any{{"_id": "d1", "fde": "on"}} // every device unreadable
	admins := []map[string]any{
		{"_id": "a1", "email": "a@x.com"},
		{"_id": "a2", "enableMultiFactor": "yes"},
	}
	ts := startComplianceServer(t, users, devices, admins)
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)

	data, err := fetchComplianceData(context.Background())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !hasWarning(data.Warnings, "users:", "1 of 2 records could not be read") {
		t.Errorf("missing users warning: %v", data.Warnings)
	}
	if data.MFA == nil || data.MFA.Unreadable != 1 {
		t.Errorf("MFA must carry the unreadable count: %+v", data.MFA)
	}
	if !hasWarning(data.Warnings, "devices:", "section unavailable") {
		t.Errorf("missing devices warning: %v", data.Warnings)
	}
	if data.FDE != nil {
		t.Errorf("all devices unreadable: FDE must be unavailable, not %+v", data.FDE)
	}
	if !hasWarning(data.Warnings, "admins:", "1 of 2 records could not be read") {
		t.Errorf("missing admins warning: %v", data.Warnings)
	}
}

func TestFetchComplianceData_EmptyFieldsNoWarning(t *testing.T) {
	setupToolTest(t)
	ts := startComplianceServer(t,
		[]map[string]any{{"_id": "u1"}},
		[]map[string]any{{"_id": "d1"}},
		[]map[string]any{{"_id": "a1"}})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	data, err := fetchComplianceData(context.Background())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(data.Warnings) != 0 {
		t.Errorf("absent fields are not drift, got warnings %v", data.Warnings)
	}
}

func TestDashboard_UnreadableRecordsWarn(t *testing.T) {
	setupToolTest(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/systemusers":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 2, "results": []map[string]any{
				{"username": "alice", "activated": true},
				{"username": "bob", "suspended": "yes"},
			}})
		case "/api/systems":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 1, "results": []map[string]any{{"os": 7}}})
		case "/api/commands", "/api/applications":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 0, "results": []map[string]any{}})
		case "/api/v2/usergroups", "/api/v2/systemgroups", "/api/v2/policies":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case "/insights/directory/v1/events/count":
			_ = json.NewEncoder(w).Encode(map[string]int{"count": 1})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchDashboardData(context.Background())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !hasWarning(data.Warnings, "users:", "1 of 2 records could not be read", "counts are incomplete") {
		t.Errorf("missing users warning: %v", data.Warnings)
	}
	if data.Users.Unreadable != 1 || data.Users.Unavailable {
		t.Errorf("users = %+v", data.Users)
	}
	if !hasWarning(data.Warnings, "devices:", "section unavailable") || !data.Devices.Unavailable {
		t.Errorf("devices must be unavailable, not zero: %+v %v", data.Devices, data.Warnings)
	}
}

func TestDashboardHTML_RendersWarnings(t *testing.T) {
	for _, s := range []string{`id="warnings"`, "data.warnings", "unavailable"} {
		if !strings.Contains(dashboardHTML, s) {
			t.Errorf("dashboard.html does not render warnings: missing %q", s)
		}
	}
}

func TestFetchDeviceViewData_UnreadableRowsWarn(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	assocs := []map[string]any{
		{"to": map[string]any{"type": "policy", "id": "pol-fde"}},
		{"to": []any{}}, // wrong shape
	}
	catalog := []map[string]any{
		{"id": "pol-fde", "name": "FDE Required"},
		{"id": "pol-bad", "name": 123},
	}
	logins := []map[string]any{{"user": "alice"}, {"user": 5}}
	disks := []map[string]any{{"mountpoint": "/", "size": 10}, {"size": "big"}}

	ts := startDeviceViewServer(t, device, nil, nil, assocs, catalog,
		[]map[string]any{}, logins, disks, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	for _, want := range [][]string{
		{"policies:", "1 of 2 records could not be read"},
		{"policy names:", "names for 1 of 2 policies could not be read"},
		{"logged_in_users:", "1 of 2 records could not be read"},
		{"disk_info:", "1 of 2 records could not be read"},
	} {
		if !hasWarning(data.Warnings, want...) {
			t.Errorf("missing warning %v in %v", want, data.Warnings)
		}
	}
	if len(data.Policies) != 1 || data.Policies[0].Name != "FDE Required" {
		t.Errorf("readable policy must still show: %+v", data.Policies)
	}
	if data.SystemInsights == nil || len(data.SystemInsights.LoggedInUsers) != 1 || len(data.SystemInsights.Disks) != 1 {
		t.Errorf("readable rows must still show: %+v", data.SystemInsights)
	}
}

func TestFetchUserViewData_UnreadableSSHKeyWarns(t *testing.T) {
	setupToolTest(t)
	user := map[string]any{"_id": "aabbccddee112233aabbcc01", "username": "alice", "activated": true}
	keys := []map[string]any{
		{"id": "k1", "name": "laptop", "public_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIabcdef a@b"},
		{"id": "k2", "name": 5},
	}
	ts := startUserViewServer(t, user, nil, nil, keys, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !hasWarning(data.Warnings, "ssh keys:", "1 of 2 records could not be read") {
		t.Errorf("missing ssh key warning: %v", data.Warnings)
	}
	if len(data.SSHKeys) != 1 {
		t.Errorf("readable key must still show: %+v", data.SSHKeys)
	}
}

func TestFetchInsightsViewData_UnreadableEventsWarn(t *testing.T) {
	setupToolTest(t)
	origNow := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFunc = origNow })

	run := func(events []map[string]any) *insightsViewData {
		ts := startInsightsServer(t, events)
		t.Cleanup(ts.Close)
		overrideInsightsClientForTest(t, ts.URL)
		data, err := fetchInsightsViewData(context.Background(), insightsViewArgs{Last: "24h"})
		if err != nil {
			t.Fatalf("fetch: %v", err)
		}
		return data
	}

	data := run([]map[string]any{
		{"timestamp": "2026-04-24T11:30:00Z", "event_type": "sso_auth"},
		{"timestamp": 5, "event_type": "sso_auth"},           // does not decode
		{"timestamp": "yesterday", "event_type": "sso_auth"}, // present, does not parse
	})
	if !hasWarning(data.Warnings, "events:", "1 of 3 events could not be read") {
		t.Errorf("missing decode warning: %v", data.Warnings)
	}
	if !hasWarning(data.Warnings, "events:", "1 of 3 events have a timestamp that could not be parsed") {
		t.Errorf("missing timestamp warning: %v", data.Warnings)
	}

	// An empty timestamp is a normal skip.
	data = run([]map[string]any{
		{"timestamp": "2026-04-24T11:30:00Z", "event_type": "sso_auth"},
		{"timestamp": "", "event_type": "sso_auth"},
		{"event_type": "sso_auth"},
	})
	if len(data.Warnings) != 0 {
		t.Errorf("empty timestamp must not warn, got %v", data.Warnings)
	}
}

func rawRecords(t *testing.T, recs []map[string]any) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, len(recs))
	for i, r := range recs {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = b
	}
	return out
}
