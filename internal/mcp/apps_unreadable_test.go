package mcp

import (
	"context"
	"encoding/json"
	"fmt"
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
	logins := []map[string]any{{"username": "alice"}, {"username": 5}}
	disks := []map[string]any{{"mountpoint": "/", "disk_size": 10, "free_space": 1}, {"disk_size": "big"}}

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

	// An event with an empty or missing timestamp is drift: counted, warned.
	data = run([]map[string]any{
		{"timestamp": "2026-04-24T11:30:00Z", "event_type": "sso_auth"},
		{"timestamp": "", "event_type": "sso_auth"},
		{"event_type": "sso_auth"},
	})
	if !hasWarning(data.Warnings, "events:", "2 of 3 events have a timestamp that could not be parsed") {
		t.Errorf("events without a timestamp must warn, got %v", data.Warnings)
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

// dashboardServer serves the dashboard's endpoints; users and devices are
// the raw /systemusers and /systems results, and usersStatus overrides the
// /systemusers status code when non-zero.
func dashboardServer(t *testing.T, users, devices []map[string]any, usersStatus int) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/systemusers":
			if usersStatus != 0 {
				w.WriteHeader(usersStatus)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": len(users), "results": users})
		case "/api/systems":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": len(devices), "results": devices})
		case "/api/commands", "/api/applications":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 3, "results": []map[string]any{{}, {}, {}}})
		case "/api/v2/usergroups", "/api/v2/systemgroups", "/api/v2/policies":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "g1"}, {"id": "g2"}})
		case "/insights/directory/v1/events/count":
			_ = json.NewEncoder(w).Encode(map[string]int{"count": 7})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	return ts
}

// Review finding 1: an unreadable-records warning is not a fetch failure.
// Every user unreadable and an empty /systems must still render the
// dashboard (with the resource and event counts that did load), not
// "all API calls failed".
func TestDashboard_AllUsersUnreadableNoDevicesStillRenders(t *testing.T) {
	setupToolTest(t)
	dashboardServer(t, []map[string]any{{"suspended": "yes"}, {"suspended": "no"}}, []map[string]any{}, 0)

	data, err := fetchDashboardData(context.Background())
	if err != nil {
		t.Fatalf("decode warnings must not fail the dashboard: %v", err)
	}
	if !data.Users.Unavailable || !hasWarning(data.Warnings, "users:", "all 2 records could not be read") {
		t.Errorf("users must be unavailable with a warning: %+v %v", data.Users, data.Warnings)
	}
	if data.Devices.Unavailable || data.Devices.Total != 0 {
		t.Errorf("devices fetched fine and are genuinely empty: %+v", data.Devices)
	}
	if data.Resources == nil || data.Resources.Commands != 3 || data.Events == nil || data.Events.Last24h != 7 {
		t.Errorf("counts that loaded must be kept: resources=%+v events=%+v", data.Resources, data.Events)
	}
}

// The bail-out still fires when the fetches themselves fail.
func TestDashboard_AllFetchesFailedStillErrors(t *testing.T) {
	setupToolTest(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	if _, err := fetchDashboardData(context.Background()); err == nil || !strings.Contains(err.Error(), "all API calls failed") {
		t.Fatalf("want all API calls failed, got %v", err)
	}
}

// Review finding 5: a failed users fetch shows n/a, not 0 users / 0% MFA.
func TestDashboard_UsersFetchFailureMarksUnavailable(t *testing.T) {
	setupToolTest(t)
	dashboardServer(t, nil, []map[string]any{{"os": "Mac OS X", "lastContact": "2026-03-31T11:30:00Z"}}, 500)

	data, err := fetchDashboardData(context.Background())
	if err != nil {
		t.Fatalf("devices loaded, dashboard must render: %v", err)
	}
	if !data.Users.Unavailable {
		t.Errorf("failed users fetch must be unavailable, got %+v", data.Users)
	}
	if data.Devices.Unavailable || data.Devices.Total != 1 {
		t.Errorf("devices = %+v", data.Devices)
	}
	if !hasWarning(data.Warnings, "listing users") {
		t.Errorf("missing fetch error: %v", data.Warnings)
	}
}

// Review findings 2 and 3: when every record in a device-view list is
// unreadable, the list is flagged unavailable so the page does not say
// "No policies applied." / "—" / no Disks section.
func TestFetchDeviceViewData_AllUnreadableMarkedUnavailable(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	ts := startDeviceViewServer(t, device, nil, nil,
		[]map[string]any{{"to": []any{}}, {"to": "pol"}},
		[]map[string]any{{"id": "pol-fde", "name": "FDE Required"}},
		[]map[string]any{},
		[]map[string]any{{"username": 5}},
		[]map[string]any{{"disk_size": "big"}},
		[]map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !data.PoliciesUnavailable || len(data.Policies) != 0 {
		t.Errorf("policies must be unavailable, not none: unavailable=%v %+v", data.PoliciesUnavailable, data.Policies)
	}
	if data.SystemInsights == nil {
		t.Fatal("system insights must be present to carry the unavailable flags")
	}
	if !data.SystemInsights.LoggedInUsersUnavailable || !data.SystemInsights.DisksUnavailable {
		t.Errorf("insights flags = %+v", data.SystemInsights)
	}
}

// Partial reads are not unavailable: readable rows still show.
func TestFetchDeviceViewData_PartialUnreadableNotUnavailable(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	ts := startDeviceViewServer(t, device, nil, nil,
		[]map[string]any{{"to": map[string]any{"type": "policy", "id": "pol-fde"}}, {"to": []any{}}},
		[]map[string]any{{"id": "pol-fde", "name": "FDE Required"}},
		[]map[string]any{},
		[]map[string]any{{"username": "alice"}, {"username": 5}},
		[]map[string]any{{"mountpoint": "/", "disk_size": 10, "free_space": 1}, {"disk_size": "big"}},
		[]map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if data.PoliciesUnavailable || data.SystemInsights.LoggedInUsersUnavailable || data.SystemInsights.DisksUnavailable {
		t.Errorf("partial reads must not be unavailable: %v %+v", data.PoliciesUnavailable, data.SystemInsights)
	}
}

// Review finding 3: every SSH key unreadable is unavailable, not "No SSH keys."
func TestFetchUserViewData_AllSSHKeysUnreadable(t *testing.T) {
	setupToolTest(t)
	user := map[string]any{"_id": "aabbccddee112233aabbcc01", "username": "alice", "activated": true}
	ts := startUserViewServer(t, user, nil, nil, []map[string]any{{"id": "k1", "name": 5}}, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !data.SSHKeysUnavailable {
		t.Errorf("all keys unreadable must be unavailable: %+v", data)
	}

	// No keys at all is a genuine "none".
	ts2 := startUserViewServer(t, user, nil, nil, []map[string]any{}, []map[string]any{})
	t.Cleanup(ts2.Close)
	overrideV1ClientForTest(t, ts2.URL)
	overrideV2ClientForTest(t, ts2.URL)
	overrideInsightsClientForTest(t, ts2.URL)
	data, err = fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if data.SSHKeysUnavailable {
		t.Error("an empty key list is none, not unavailable")
	}
}

func TestDeviceAndUserHTML_RenderUnavailable(t *testing.T) {
	for _, s := range []string{"data.policies_unavailable", "insights.logged_in_users_unavailable", "insights.disks_unavailable"} {
		if !strings.Contains(deviceHTML, s) {
			t.Errorf("device.html does not render %q", s)
		}
	}
	if !strings.Contains(userHTML, "data.ssh_keys_unavailable") {
		t.Error("user.html does not render ssh_keys_unavailable")
	}
}

// Review findings 4 and 6: the compliance section-drop branches.
func TestFetchComplianceData_SectionDrops(t *testing.T) {
	setupToolTest(t)
	origNow := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFunc = origNow })

	okUser := map[string]any{"_id": "u1", "activated": true, "totp_enabled": true}
	badUser := map[string]any{"_id": "u2", "activated": "yes"}
	okDevice := map[string]any{"_id": "d1", "os": "Mac OS X", "fde": map[string]any{"active": true}}
	badDevice := map[string]any{"_id": "d2", "fde": "on"}
	admins := func(n, bad int) []map[string]any {
		out := make([]map[string]any, n)
		for i := range out {
			if i < bad {
				out[i] = map[string]any{"_id": "a", "enableMultiFactor": "yes"}
			} else {
				out[i] = map[string]any{"_id": "a", "email": "a@x.com"}
			}
		}
		return out
	}

	run := func(users, devices, adm []map[string]any) (*complianceData, error) {
		ts := startComplianceServer(t, users, devices, adm)
		t.Cleanup(ts.Close)
		overrideV1ClientForTest(t, ts.URL)
		return fetchComplianceData(context.Background())
	}

	t.Run("users all unreadable", func(t *testing.T) {
		data, err := run([]map[string]any{badUser, badUser}, []map[string]any{okDevice}, admins(1, 0))
		if err != nil {
			t.Fatal(err)
		}
		if data.MFA != nil || data.Passwords != nil {
			t.Errorf("MFA and Passwords must be unavailable: %+v %+v", data.MFA, data.Passwords)
		}
		if !hasWarning(data.Warnings, "users:", "all 2 records could not be read") {
			t.Errorf("warnings = %v", data.Warnings)
		}
	})

	limit := complianceListLimit
	t.Run("admins beyond the limit: every attempted record unreadable drops the section", func(t *testing.T) {
		data, err := run([]map[string]any{okUser}, []map[string]any{okDevice}, admins(limit+50, limit))
		if err != nil {
			t.Fatal(err)
		}
		if data.Admins != nil {
			t.Errorf("admins must be unavailable, got %d listed", len(data.Admins.List))
		}
		if !hasWarning(data.Warnings, "admins:", fmt.Sprintf("all %d records could not be read", limit)) {
			t.Errorf("warning must count what was attempted: %v", data.Warnings)
		}
	})

	t.Run("admins beyond the limit: partial unreadable keeps the section", func(t *testing.T) {
		data, err := run([]map[string]any{okUser}, []map[string]any{okDevice}, admins(limit+50, 1))
		if err != nil {
			t.Fatal(err)
		}
		if data.Admins == nil || len(data.Admins.List) != limit-1 {
			t.Errorf("admins = %+v", data.Admins)
		}
		if !hasWarning(data.Warnings, "admins:", fmt.Sprintf("1 of %d records could not be read", limit)) {
			t.Errorf("warnings = %v", data.Warnings)
		}
	})

	t.Run("all three unreadable", func(t *testing.T) {
		_, err := run([]map[string]any{badUser}, []map[string]any{badDevice}, admins(2, 2))
		if err == nil || !strings.Contains(err.Error(), "all compliance sub-fetches failed or were unreadable") ||
			!strings.Contains(err.Error(), "users: all 1 records could not be read") ||
			!strings.Contains(err.Error(), "devices:") || !strings.Contains(err.Error(), "admins:") {
			t.Fatalf("want all compliance sub-fetches failed, got %v", err)
		}
	})
}

// A real fetch failure elsewhere (commands) plus every user unreadable and
// no devices: users were fetched, so the dashboard still renders with both
// the fetch error and the unreadable warning. Guards against the bail-out
// treating "fetched but unreadable" as "nothing loaded".
func TestDashboard_FetchErrorPlusUnreadableUsersStillRenders(t *testing.T) {
	setupToolTest(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/systemusers":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 1, "results": []map[string]any{{"suspended": "yes"}}})
		case "/api/systems", "/api/applications":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 0, "results": []map[string]any{}})
		case "/api/commands":
			w.WriteHeader(500)
		case "/api/v2/usergroups", "/api/v2/systemgroups", "/api/v2/policies":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case "/insights/directory/v1/events/count":
			_ = json.NewEncoder(w).Encode(map[string]int{"count": 0})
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
		t.Fatalf("users were fetched; the dashboard must render: %v", err)
	}
	if !data.Users.Unavailable || !hasWarning(data.Warnings, "users:", "all 1 records could not be read") {
		t.Errorf("users = %+v, warnings = %v", data.Users, data.Warnings)
	}
	if !hasWarning(data.Warnings, "commands") {
		t.Errorf("the commands fetch error must still be reported: %v", data.Warnings)
	}
}

// Review 2: every event unreadable (or with an unparsable timestamp) is
// unavailable, not "no events"; empty timestamps alone are a normal "none".
func TestFetchInsightsViewData_EventsUnavailable(t *testing.T) {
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
	if d := run([]map[string]any{{"timestamp": 5}, {"timestamp": "yesterday"}}); !d.EventsUnavailable {
		t.Errorf("all unreadable/unparsable must be unavailable: %+v", d)
	}
	if d := run([]map[string]any{{"timestamp": "2026-04-24T11:30:00Z"}, {"timestamp": 5}}); d.EventsUnavailable {
		t.Error("a partial read is not unavailable")
	}
	if d := run([]map[string]any{{"timestamp": ""}, {"event_type": "x"}}); !d.EventsUnavailable || len(d.Warnings) == 0 {
		t.Errorf("events without a timestamp are unreadable, not none: %+v", d)
	}
}

// Review 2: an unreadable uptime record is disclosed, not shown as "—".
func TestFetchDeviceViewData_UnreadableUptimeWarns(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	ts := startDeviceViewServer(t, device, nil, nil, []map[string]any{}, []map[string]any{},
		[]map[string]any{{"total_seconds": "long"}}, []map[string]any{}, []map[string]any{}, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !hasWarning(data.Warnings, "uptime:", "could not be read") {
		t.Errorf("missing uptime warning: %v", data.Warnings)
	}
	if data.SystemInsights == nil || !data.SystemInsights.UptimeUnavailable {
		t.Errorf("uptime must be flagged unavailable, got %+v", data.SystemInsights)
	}
}

// Review 3: an unreadable policy-name record leaves the policy's name
// unknown, not "unnamed".
func TestFetchDeviceViewData_UnreadablePolicyNameFlagged(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	ts := startDeviceViewServer(t, device, nil, nil,
		[]map[string]any{{"to": map[string]any{"type": "policy", "id": "pol-a"}}, {"to": map[string]any{"type": "policy", "id": "pol-b"}}},
		[]map[string]any{{"id": "pol-a", "name": "A"}, {"id": "pol-b", "name": 123}},
		[]map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	got := map[string]policyRef{}
	for _, p := range data.Policies {
		got[p.ID] = p
	}
	if got["pol-a"].Name != "A" || got["pol-a"].NameUnavailable {
		t.Errorf("readable name: %+v", got["pol-a"])
	}
	if !got["pol-b"].NameUnavailable {
		t.Errorf("unreadable name must be flagged: %+v", got["pol-b"])
	}
}

// Review 3: a present but unparsable lastContact is drift: counted and
// warned, not a confident "Offline". An empty one is still Offline.
func TestAggregateDeviceStats_BadLastContact(t *testing.T) {
	now := time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)
	s, _ := aggregateDeviceStats(rawRecords(t, []map[string]any{
		{"os": "Mac OS X", "lastContact": "last tuesday"},
		{"os": "Mac OS X", "lastContact": ""},
		{"os": "Mac OS X", "lastContact": "2026-03-31T11:30:00Z"},
	}), now)
	if s.BadLastContact != 1 || s.Connectivity.Offline != 1 || s.Connectivity.Online != 1 {
		t.Errorf("stats = %+v", s)
	}

	setupToolTest(t)
	dashboardServer(t, []map[string]any{{"username": "a"}}, []map[string]any{{"os": "Mac OS X", "lastContact": "last tuesday"}}, 0)
	data, err := fetchDashboardData(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarning(data.Warnings, "devices:", "1 of 1 have a last-contact time that could not be parsed") {
		t.Errorf("warnings = %v", data.Warnings)
	}
}

func TestConnectivityBucket_UnparsableIsUnknown(t *testing.T) {
	now := time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)
	if got := connectivityBucket("last tuesday", now); got != "unknown" {
		t.Errorf("unparsable = %q, want unknown", got)
	}
	if got := connectivityBucket("", now); got != "offline" {
		t.Errorf("empty = %q, want offline", got)
	}
}

func TestFetchDeviceViewData_UnparsableLastContactWarns(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X", "lastContact": "last tuesday"}
	ts := startDeviceViewServer(t, device, nil, nil, []map[string]any{}, []map[string]any{},
		[]map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if data.Status.Connectivity != "unknown" || !hasWarning(data.Warnings, "status:", "could not be parsed") {
		t.Errorf("connectivity=%q warnings=%v", data.Status.Connectivity, data.Warnings)
	}
}

// Review 4: when the whole /policies catalog fetch fails, names are unknown.
func TestFetchDeviceViewData_PolicyCatalogFailureFlagsNames(t *testing.T) {
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	stub := startDeviceViewServer(t, device, nil, nil,
		[]map[string]any{{"to": map[string]any{"type": "policy", "id": "pol-a"}}},
		[]map[string]any{},
		[]map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{})
	t.Cleanup(stub.Close)
	inner := stub.Config.Handler
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/policies" {
			w.WriteHeader(403) // the whole catalog fetch fails (a 5xx would be retried)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(data.Policies) != 1 || !data.Policies[0].NameUnavailable {
		t.Errorf("policies = %+v warnings = %v", data.Policies, data.Warnings)
	}
}

// Sweep of #205: the devices fetch failing while users succeed must show the
// devices section as unavailable (n/a), not 0 devices.
func TestDashboard_DevicesFetchFailureMarksUnavailable(t *testing.T) {
	setupToolTest(t)
	inner := dashboardServer(t, []map[string]any{{"username": "a", "activated": true}}, []map[string]any{}, 0).Config.Handler
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/systems" {
			w.WriteHeader(403) // not retried
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)

	data, err := fetchDashboardData(context.Background())
	if err != nil {
		t.Fatalf("users loaded, dashboard must render: %v", err)
	}
	if !data.Devices.Unavailable || data.Users.Unavailable {
		t.Errorf("devices=%+v users=%+v", data.Devices, data.Users)
	}
	if !hasWarning(data.Warnings, "listing devices") {
		t.Errorf("missing fetch error: %v", data.Warnings)
	}
}
