package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Live shapes probed 2026-12-01 against the manual test org (`jc devices get`,
// `jc api get /systeminsights/...`):
//
//	device:           top-level "mdm": {provisioned, vendor, ...}; no "mdmEnrollment"
//	uptime:           "total_seconds" is a STRING; days/hours/minutes/seconds are ints
//	logged_in_users:  "username", "type", "time" (int epoch), "host", "tty", "pid"
//	disk_info:        not probed (the org returned no rows); the spec lists
//	                  "disk_size", the older decoder read "size"/"free"
func liveDeviceData(t *testing.T, device map[string]any, assocs, uptime, liu, disks []map[string]any) *deviceViewData {
	t.Helper()
	setupToolTest(t)
	if device == nil {
		device = map[string]any{}
	}
	device["_id"] = "bb11cc22dd33ee44ff550001"
	device["hostname"] = "alice-mbp"
	ts := startDeviceViewServer(t, device, nil, nil, assocs,
		[]map[string]any{{"id": "pol-fde", "name": "FDE Required"}}, uptime, liu, disks, []map[string]any{})
	t.Cleanup(ts.Close)
	overrideV1ClientForTest(t, ts.URL)
	overrideV2ClientForTest(t, ts.URL)
	overrideInsightsClientForTest(t, ts.URL)
	data, err := fetchDeviceViewData(context.Background(), deviceViewArgs{Device: "alice-mbp"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	return data
}

func TestFetchDeviceViewData_LiveUptimeShapes(t *testing.T) {
	cases := []struct {
		name string
		row  map[string]any
		want int64
		ok   bool
	}{
		{"string total_seconds", map[string]any{"total_seconds": "273600", "days": 3, "hours": 4, "minutes": 0, "seconds": 0}, 273600, true},
		{"numeric total_seconds", map[string]any{"total_seconds": 273600}, 273600, true},
		{"parts only", map[string]any{"days": 3, "hours": 4, "minutes": 1, "seconds": 2}, 273662, true},
		{"unparsable string", map[string]any{"total_seconds": "long"}, 0, false},
		{"no usable field", map[string]any{"foo": 1}, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := liveDeviceData(t, nil, nil, []map[string]any{c.row}, nil, nil)
			in := d.SystemInsights
			if in == nil {
				t.Fatal("no system insights")
			}
			if c.ok {
				if in.UptimeUnavailable || in.UptimeSeconds != c.want || hasWarning(d.Warnings, "uptime") {
					t.Errorf("uptime=%d unavailable=%v warnings=%v", in.UptimeSeconds, in.UptimeUnavailable, d.Warnings)
				}
			} else if !in.UptimeUnavailable || !hasWarning(d.Warnings, "uptime: the uptime record could not be read") {
				t.Errorf("unreadable uptime must be unavailable and warned: %+v %v", in, d.Warnings)
			}
		})
	}
}

func TestFetchDeviceViewData_LiveSessionsShape(t *testing.T) {
	rows := []map[string]any{
		{"username": "alice", "type": "user", "time": 1779264000, "host": "console", "tty": "ttys000", "pid": 12},
	}
	d := liveDeviceData(t, nil, nil, nil, rows, nil)
	in := d.SystemInsights
	if in == nil || len(in.LoggedInUsers) != 1 || in.LoggedInUsers[0].User != "alice" ||
		in.LoggedInUsers[0].Time != "1779264000" || in.LoggedInUsers[0].Host != "console" {
		t.Fatalf("sessions = %+v", in)
	}
	if in.LoggedInUsersUnavailable || hasWarning(d.Warnings, "logged_in_users") {
		t.Errorf("unexpected unavailable/warning: %+v %v", in, d.Warnings)
	}
	// A row without the live key (the old "user") is unreadable, not blank.
	d = liveDeviceData(t, nil, nil, nil, []map[string]any{{"user": "alice"}}, nil)
	if !d.SystemInsights.LoggedInUsersUnavailable || !hasWarning(d.Warnings, "logged_in_users") {
		t.Errorf("a row without username must be counted and warned: %+v %v", d.SystemInsights, d.Warnings)
	}
}

func TestFetchDeviceViewData_MDMShapes(t *testing.T) {
	d := liveDeviceData(t, map[string]any{"mdm": map[string]any{"provisioned": true, "vendor": "jumpcloud"}}, nil, nil, nil, nil)
	if !d.Status.MDMEnrolled || d.Status.MDMUnknown {
		t.Errorf("provisioned mdm = %+v", d.Status)
	}
	d = liveDeviceData(t, map[string]any{"mdm": map[string]any{"provisioned": false, "vendor": "none"}}, nil, nil, nil, nil)
	if d.Status.MDMEnrolled || d.Status.MDMUnknown {
		t.Errorf("unprovisioned mdm = %+v", d.Status)
	}
	// No mdm object, or one without `provisioned`: unknown, not "not enrolled".
	for _, dev := range []map[string]any{{}, {"mdm": map[string]any{"vendor": "none"}}} {
		if d = liveDeviceData(t, dev, nil, nil, nil, nil); d.Status.MDMEnrolled || !d.Status.MDMUnknown {
			t.Errorf("%v = %+v", dev, d.Status)
		}
	}
}

func TestFetchDeviceViewData_DiskShapes(t *testing.T) {
	d := liveDeviceData(t, nil, nil, nil, nil, []map[string]any{
		{"name": "/dev/disk1", "mountpoint": "/", "disk_size": "500000000000", "free_space": "120000000000"},
	})
	if len(d.SystemInsights.Disks) != 1 || d.SystemInsights.Disks[0].SizeBytes != 500_000_000_000 ||
		d.SystemInsights.Disks[0].FreeBytes != 120_000_000_000 {
		t.Errorf("disks = %+v", d.SystemInsights.Disks)
	}
	// No usable size/free: counted and warned, never "0 B free".
	d = liveDeviceData(t, nil, nil, nil, nil, []map[string]any{{"name": "/dev/disk1", "mountpoint": "/"}})
	if len(d.SystemInsights.Disks) != 0 || !d.SystemInsights.DisksUnavailable || !hasWarning(d.Warnings, "disk_info") {
		t.Errorf("row without size/free: %+v %v", d.SystemInsights, d.Warnings)
	}
}

func TestFetchDeviceViewData_AssociationWithoutToIsUnreadable(t *testing.T) {
	d := liveDeviceData(t, nil, []map[string]any{{"type": "policy"}}, nil, nil, nil)
	if !d.PoliciesUnavailable || !hasWarning(d.Warnings, "policies") {
		t.Errorf("record without to: unavailable=%v warnings=%v", d.PoliciesUnavailable, d.Warnings)
	}
}

func TestFetchInsightsViewData_CountWithoutCountKeyIsUnavailable(t *testing.T) {
	setupToolTest(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/events/count" {
			_ = json.NewEncoder(w).Encode(map[string]any{"total": 7})
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(ts.Close)
	overrideInsightsClientForTest(t, ts.URL)
	if d, err := fetchInsightsViewData(context.Background(), insightsViewArgs{Last: "24h"}); err == nil {
		t.Errorf("a count body without count must be an error, not 0 events: %+v", d)
	}
}
