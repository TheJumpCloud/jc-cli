package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
)

// A section whose API client could not even be created is as unavailable as
// one whose fetch failed: it must be flagged, not rendered as 0 or "none".

func failV2Client(t *testing.T) {
	t.Helper()
	orig := newV2ClientFunc
	newV2ClientFunc = func() (*api.V2Client, error) { return nil, errors.New("no v2 client") }
	t.Cleanup(func() { newV2ClientFunc = orig })
}

func failInsightsClient(t *testing.T) {
	t.Helper()
	orig := newInsightsClientFunc
	newInsightsClientFunc = func() (*api.InsightsClient, error) { return nil, errors.New("no insights client") }
	t.Cleanup(func() { newInsightsClientFunc = orig })
}

func TestDashboard_ClientCreationFailureFlagsCounts(t *testing.T) {
	t.Run("v2", func(t *testing.T) {
		setupToolTest(t)
		dashboardServer(t, []map[string]any{{"username": "a"}}, []map[string]any{}, 0)
		failV2Client(t)
		data, err := fetchDashboardData(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		r := data.Resources
		if !r.UserGroupsUnavailable || !r.DeviceGroupsUnavailable || !r.PoliciesUnavailable {
			t.Errorf("v2 counts must be unavailable: %+v", r)
		}
	})
	t.Run("insights", func(t *testing.T) {
		setupToolTest(t)
		dashboardServer(t, []map[string]any{{"username": "a"}}, []map[string]any{}, 0)
		failInsightsClient(t)
		data, err := fetchDashboardData(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !data.Events.Unavailable {
			t.Errorf("events must be unavailable: %+v", data.Events)
		}
	})
	// The V1 client-creation path for commands/applications is not tested
	// here: a V1 client failure also fails users and devices, so the
	// dashboard returns "all API calls failed" and the flags are never shown.
}

func deviceFixture() map[string]any {
	return map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
}

func TestFetchDeviceViewData_V2ClientFailureFlagsSections(t *testing.T) {
	setupToolTest(t)
	ts := startDeviceViewServer(t, deviceFixture(), nil, nil, []map[string]any{}, []map[string]any{},
		[]map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	failV2Client(t)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !data.GroupsUnavailable || !data.PoliciesUnavailable {
		t.Errorf("groups=%v policies=%v, want both unavailable", data.GroupsUnavailable, data.PoliciesUnavailable)
	}
	si := data.SystemInsights
	if si == nil || !si.UptimeUnavailable || !si.LoggedInUsersUnavailable || !si.DisksUnavailable {
		t.Errorf("system insights must be flagged unavailable: %+v", si)
	}
}

func TestFetchDeviceViewData_UnreadableGroupAssociationFlagsGroups(t *testing.T) {
	setupToolTest(t)
	ts := startDeviceViewServer(t, deviceFixture(), []map[string]any{{"id": 5}}, nil, []map[string]any{}, []map[string]any{},
		[]map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !data.GroupsUnavailable {
		t.Errorf("an unreadable group association must flag groups unavailable; warnings=%v", data.Warnings)
	}
}

func userFixture() map[string]any {
	return map[string]any{"_id": "aabbccddee112233aabbcc01", "username": "alice", "activated": true}
}

func TestFetchUserViewData_GroupFailuresFlagGroups(t *testing.T) {
	t.Run("v2 client", func(t *testing.T) {
		setupToolTest(t)
		ts := startUserViewServer(t, userFixture(), nil, nil, []map[string]any{}, []map[string]any{})
		t.Cleanup(ts.Close)
		overrideV1ClientForTest(t, ts.URL)
		overrideInsightsClientForTest(t, ts.URL)
		failV2Client(t)
		data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
		if err != nil {
			t.Fatalf("fetch: %v", err)
		}
		if !data.GroupsUnavailable {
			t.Error("groups must be unavailable when the v2 client cannot be created")
		}
	})
	t.Run("unreadable association", func(t *testing.T) {
		setupToolTest(t)
		ts := startUserViewServer(t, userFixture(), []map[string]any{{"id": 5}}, nil, []map[string]any{}, []map[string]any{})
		t.Cleanup(ts.Close)
		overrideV1ClientForTest(t, ts.URL)
		overrideV2ClientForTest(t, ts.URL)
		overrideInsightsClientForTest(t, ts.URL)
		data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
		if err != nil {
			t.Fatalf("fetch: %v", err)
		}
		if !data.GroupsUnavailable {
			t.Errorf("an unreadable group association must flag groups unavailable; warnings=%v", data.Warnings)
		}
	})
}

// The compliance comment documents both causes of "every section
// unavailable"; this covers the fetch-failure half.
func TestFetchComplianceData_AllFetchesFailedIsAnError(t *testing.T) {
	setupToolTest(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403) // not retried
	}))
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	_, err := fetchComplianceData(context.Background())
	if err == nil || !strings.Contains(err.Error(), "all compliance sub-fetches failed or were unreadable") {
		t.Fatalf("want the all-unavailable error, got %v", err)
	}
	for _, s := range []string{"listing users:", "listing devices:", "listing admins:"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error must name the %s failure: %v", s, err)
		}
	}
}

// failingInsights wraps a stub so every Directory Insights request fails
// (403: not retried) while the rest of the API answers normally.
func failingInsights(t *testing.T, inner http.Handler) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/insights/") {
			w.WriteHeader(403)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestFetchUserViewData_RecentEventsFailureFlagged(t *testing.T) {
	for _, mode := range []string{"client", "query"} {
		t.Run(mode, func(t *testing.T) {
			setupToolTest(t)
			stub := startUserViewServer(t, userFixture(), nil, nil, []map[string]any{}, []map[string]any{})
			t.Cleanup(stub.Close)
			url := failingInsights(t, stub.Config.Handler)
			overrideV1ClientForTest(t, url)
			overrideV2ClientForTest(t, url)
			overrideInsightsClientForTest(t, url)
			if mode == "client" {
				failInsightsClient(t)
			}
			data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
			if !data.RecentEventsUnavailable {
				t.Errorf("recent events must be unavailable; warnings=%v", data.Warnings)
			}
		})
	}
}

func TestFetchDeviceViewData_RecentEventsFailureFlagged(t *testing.T) {
	for _, mode := range []string{"client", "query"} {
		t.Run(mode, func(t *testing.T) {
			setupToolTest(t)
			stub := startDeviceViewServer(t, deviceFixture(), nil, nil, []map[string]any{}, []map[string]any{},
				[]map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{})
			t.Cleanup(stub.Close)
			url := failingInsights(t, stub.Config.Handler)
			overrideV1ClientForTest(t, url)
			overrideV2ClientForTest(t, url)
			overrideInsightsClientForTest(t, url)
			if mode == "client" {
				failInsightsClient(t)
			}
			data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
			if !data.RecentEventsUnavailable {
				t.Errorf("recent events must be unavailable; warnings=%v", data.Warnings)
			}
		})
	}
}

// A successful, empty events query is "no activity", not unavailable.
func TestFetchUserViewData_EmptyRecentEventsNotUnavailable(t *testing.T) {
	setupToolTest(t)
	stub := startUserViewServer(t, userFixture(), nil, nil, []map[string]any{}, []map[string]any{})
	t.Cleanup(stub.Close)
	overrideV1ClientForTest(t, stub.URL)
	overrideV2ClientForTest(t, stub.URL)
	overrideInsightsClientForTest(t, stub.URL)
	data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if data.RecentEventsUnavailable {
		t.Error("an empty events result is none, not unavailable")
	}
}
