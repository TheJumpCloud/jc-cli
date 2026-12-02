package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

// A section whose fetch FAILED is flagged unavailable in the view data, so
// the page shows "Unavailable" and not the empty-state text (see
// docs/solutions/conventions/absent-data-is-not-evidence-2026-09-21.md).

// failingProxy forwards to upstream, except that a request whose path
// contains one of failPaths gets a 500.
func failingProxy(t *testing.T, upstream *httptest.Server, failPaths ...string) *httptest.Server {
	t.Helper()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, p := range failPaths {
			if strings.Contains(r.URL.Path, p) {
				w.WriteHeader(http.StatusBadRequest) // not retried, unlike a 5xx
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func deviceDataWithFailing(t *testing.T, failPath string) *deviceViewData {
	t.Helper()
	setupToolTest(t)
	device := map[string]any{"_id": "bb11cc22dd33ee44ff550001", "hostname": "alice-mbp", "os": "Mac OS X"}
	up := startDeviceViewServer(t, device, nil, nil,
		[]map[string]any{{"to": map[string]any{"type": "policy", "id": "pol-fde"}}},
		[]map[string]any{{"id": "pol-fde", "name": "FDE Required"}},
		[]map[string]any{{"total_seconds": 100}}, []map[string]any{{"username": "alice"}},
		[]map[string]any{{"mountpoint": "/", "disk_size": 10, "free_space": 1}}, []map[string]any{})
	t.Cleanup(up.Close)
	ts := failingProxy(t, up, failPath)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	return data
}

func TestFetchDeviceViewData_FailedFetchIsUnavailable(t *testing.T) {
	t.Run("policy associations", func(t *testing.T) {
		d := deviceDataWithFailing(t, "/associations")
		if !d.PoliciesUnavailable || !hasWarning(d.Warnings, "policies (associations)") {
			t.Errorf("PoliciesUnavailable=%v warnings=%v", d.PoliciesUnavailable, d.Warnings)
		}
	})
	t.Run("groups", func(t *testing.T) {
		d := deviceDataWithFailing(t, "/memberof")
		if !d.GroupsUnavailable || len(d.Warnings) == 0 {
			t.Errorf("GroupsUnavailable=%v warnings=%v", d.GroupsUnavailable, d.Warnings)
		}
	})
	t.Run("logged_in_users", func(t *testing.T) {
		d := deviceDataWithFailing(t, "/logged_in_users")
		if d.SystemInsights == nil || !d.SystemInsights.LoggedInUsersUnavailable || !hasWarning(d.Warnings, "logged_in_users") {
			t.Errorf("insights=%+v warnings=%v", d.SystemInsights, d.Warnings)
		}
		if d.SystemInsights.DisksUnavailable || d.SystemInsights.UptimeUnavailable {
			t.Errorf("only sessions failed: %+v", d.SystemInsights)
		}
	})
	t.Run("disk_info", func(t *testing.T) {
		d := deviceDataWithFailing(t, "/disk_info")
		if d.SystemInsights == nil || !d.SystemInsights.DisksUnavailable || !hasWarning(d.Warnings, "disk_info") {
			t.Errorf("insights=%+v warnings=%v", d.SystemInsights, d.Warnings)
		}
	})
	t.Run("uptime", func(t *testing.T) {
		d := deviceDataWithFailing(t, "/systeminsights/uptime")
		if d.SystemInsights == nil || !d.SystemInsights.UptimeUnavailable || !hasWarning(d.Warnings, "uptime") {
			t.Errorf("insights=%+v warnings=%v", d.SystemInsights, d.Warnings)
		}
	})
	t.Run("nothing failed sets no flag", func(t *testing.T) {
		d := deviceDataWithFailing(t, "/no-such-path")
		if d.PoliciesUnavailable || d.GroupsUnavailable || d.SystemInsights.UptimeUnavailable ||
			d.SystemInsights.LoggedInUsersUnavailable || d.SystemInsights.DisksUnavailable {
			t.Errorf("unexpected unavailable flag: %+v %+v", d, d.SystemInsights)
		}
	})
}

func userDataWithFailing(t *testing.T, failPath string) *userViewData {
	t.Helper()
	setupToolTest(t)
	user := map[string]any{"_id": "aabbccddee112233aabbcc01", "username": "alice", "activated": true}
	up := startUserViewServer(t, user, nil, nil,
		[]map[string]any{{"id": "k1", "name": "laptop"}}, []map[string]any{})
	t.Cleanup(up.Close)
	ts := failingProxy(t, up, failPath)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchUserViewData(context.Background(), userViewArgs{User: "alice"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	return data
}

func TestFetchUserViewData_FailedFetchIsUnavailable(t *testing.T) {
	t.Run("ssh keys", func(t *testing.T) {
		d := userDataWithFailing(t, "/sshkeys")
		if !d.SSHKeysUnavailable || !hasWarning(d.Warnings, "ssh keys") {
			t.Errorf("SSHKeysUnavailable=%v warnings=%v", d.SSHKeysUnavailable, d.Warnings)
		}
	})
	t.Run("groups", func(t *testing.T) {
		d := userDataWithFailing(t, "/memberof")
		if !d.GroupsUnavailable || len(d.Warnings) == 0 {
			t.Errorf("GroupsUnavailable=%v warnings=%v", d.GroupsUnavailable, d.Warnings)
		}
	})
	t.Run("nothing failed sets no flag", func(t *testing.T) {
		d := userDataWithFailing(t, "/no-such-path")
		if d.SSHKeysUnavailable || d.GroupsUnavailable {
			t.Errorf("unexpected unavailable flag: %+v", d)
		}
	})
}

func TestFetchDashboardData_FailedCountsAreUnavailable(t *testing.T) {
	run := func(t *testing.T, failPath string) *dashboardData {
		t.Helper()
		setupToolTest(t)
		ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/systemusers":
				_, _ = w.Write([]byte(`{"totalCount":1,"results":[{"_id":"u1","activated":true}]}`))
			case "/api/systems":
				_, _ = w.Write([]byte(`{"totalCount":0,"results":[]}`))
			case "/api/commands", "/api/applications":
				_, _ = w.Write([]byte(`{"totalCount":0,"results":[]}`))
			case "/api/v2/usergroups", "/api/v2/systemgroups", "/api/v2/policies":
				_, _ = w.Write([]byte(`[]`))
			case "/insights/directory/v1/events/count":
				_, _ = w.Write([]byte(`{"count":0}`))
			default:
				w.WriteHeader(404)
			}
		}))
		t.Cleanup(ok.Close)
		ts := failingProxy(t, ok, failPath)
		overrideV1ClientForTest(t, ts.URL)
		overrideV2ClientForTest(t, ts.URL)
		overrideInsightsClientForTest(t, ts.URL)
		data, err := fetchDashboardData(context.Background())
		if err != nil {
			t.Fatalf("fetch: %v", err)
		}
		return data
	}
	flags := func(d *dashboardData) map[string]bool {
		r := d.Resources
		return map[string]bool{
			"/usergroups": r.UserGroupsUnavailable, "/systemgroups": r.DeviceGroupsUnavailable,
			"/policies": r.PoliciesUnavailable, "/commands": r.CommandsUnavailable,
			"/applications": r.ApplicationsUnavailable, "/events/count": d.Events.Unavailable,
		}
	}
	for _, path := range []string{"/usergroups", "/systemgroups", "/policies", "/commands", "/applications", "/events/count"} {
		t.Run(path, func(t *testing.T) {
			d := run(t, path)
			for p, got := range flags(d) {
				if want := p == path; got != want {
					t.Errorf("failing %s: flag for %s = %v, want %v", path, p, got, want)
				}
			}
			if len(d.Warnings) == 0 {
				t.Error("the fetch error must stay in the warnings")
			}
		})
	}
	t.Run("nothing failed", func(t *testing.T) {
		d := run(t, "/no-such-path")
		for p, got := range flags(d) {
			if got {
				t.Errorf("flag for %s set though its fetch succeeded", p)
			}
		}
	})
}
