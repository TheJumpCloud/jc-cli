package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Live shapes probed 2026-12-01/02 against the manual test org (`jc devices
// get` on 10 devices, `jc api get /systeminsights/...`):
//
//	device:           top-level "mdm": {vendor, enrollmentType, userApproved, dep,
//	                  profileIdentifier, providerId, lostModeStatus,
//	                  internal{deviceId (macOS) | windowsDeviceId (Windows)}, windows{upn}};
//	                  no "mdmEnrollment" and no enrolled/provisioned flag
//	uptime:           "total_seconds" is a STRING; days/hours/minutes/seconds are ints
//	logged_in_users:  "username", "type", "time" (int epoch), "host", "tty", "pid";
//	                  types seen: user, active (with a username) and boot_time,
//	                  dead (macOS, empty username)
//	disk_info:        physical disks: "name", "disk_size" (STRING), "type",
//	                  "manufacturer", "partitions", ...; no free space, no mount point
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
	// A live macOS device (ids redacted): a user session plus boot_time and
	// dead records, which have no username and are not sessions.
	rows := []map[string]any{
		{"host": "", "id": "1", "pid": 168, "time": 1793908800, "tty": "console", "type": "user", "username": "alice"},
		{"host": "", "id": "2", "pid": 0, "time": 1793908757, "tty": "", "type": "boot_time", "username": ""},
		{"host": "", "id": "3", "pid": 0, "time": 1793900000, "tty": "ttys001", "type": "dead", "username": ""},
	}
	d := liveDeviceData(t, nil, nil, nil, rows, nil)
	in := d.SystemInsights
	if in == nil || len(in.LoggedInUsers) != 1 || in.LoggedInUsers[0].User != "alice" ||
		in.LoggedInUsers[0].Time != "1793908800" {
		t.Fatalf("sessions = %+v", in)
	}
	if in.LoggedInUsersUnavailable || hasWarning(d.Warnings, "logged_in_users") {
		t.Errorf("boot_time/dead rows must not warn: %+v %v", in, d.Warnings)
	}
	// Windows reports "active" sessions.
	d = liveDeviceData(t, nil, nil, nil, []map[string]any{{"type": "active", "username": "bob", "time": 1793908800}}, nil)
	if len(d.SystemInsights.LoggedInUsers) != 1 || hasWarning(d.Warnings, "logged_in_users") {
		t.Errorf("active session: %+v %v", d.SystemInsights, d.Warnings)
	}
	// An "active" (Windows session) row without a username is drift, not a
	// boot record: counted and warned.
	d = liveDeviceData(t, nil, nil, nil, []map[string]any{{"type": "active", "username": "", "time": 1}}, nil)
	if !d.SystemInsights.LoggedInUsersUnavailable || !hasWarning(d.Warnings, "logged_in_users") {
		t.Errorf("active row without username must warn: %+v %v", d.SystemInsights, d.Warnings)
	}
	// Only non-session records: the device has no logins, not an unknown list.
	d = liveDeviceData(t, nil, nil, nil, rows[1:], nil)
	if d.SystemInsights != nil && d.SystemInsights.LoggedInUsersUnavailable {
		t.Errorf("only boot_time/dead must not be unavailable: %+v", d.SystemInsights)
	}
	// A session row without the live key (the old "user") is unreadable.
	d = liveDeviceData(t, nil, nil, nil, []map[string]any{{"type": "user", "user": "alice"}}, nil)
	if !d.SystemInsights.LoggedInUsersUnavailable || !hasWarning(d.Warnings, "logged_in_users") {
		t.Errorf("a session row without username must be counted and warned: %+v %v", d.SystemInsights, d.Warnings)
	}
}

func TestFetchDeviceViewData_MDMShapes(t *testing.T) {
	// The three shapes seen live on 2026-12-02 (ids redacted), plus an
	// absent object and a vendor with no enrolment evidence.
	enrolledMac := map[string]any{"vendor": "internal", "enrollmentType": "device", "userApproved": true, "dep": false,
		"profileIdentifier": "com.jumpcloud.mdm", "providerId": "", "lostModeStatus": "",
		"internal": map[string]any{"deviceId": "6adb8d357ec0ff0001d101ea"}}
	enrolledWindows := map[string]any{"vendor": "internal", "enrollmentType": "unknown", "userApproved": false, "dep": false,
		"providerId": "JumpCloudMDM", "internal": map[string]any{"windowsDeviceId": "0123456789abcdef0123456789abcdef"},
		"windows": map[string]any{"upn": "JumpCloud@agent.enrolled"}}
	undecided := map[string]any{"vendor": "internal", "enrollmentType": "unknown", "userApproved": false, "dep": false}
	unmanaged := map[string]any{"vendor": "none", "enrollmentType": "unknown", "userApproved": false, "dep": false}
	for _, c := range []struct {
		name              string
		dev               map[string]any
		enrolled, unknown bool
	}{
		{"enrolled mac", map[string]any{"mdm": enrolledMac}, true, false},
		{"vendor none", map[string]any{"mdm": unmanaged}, false, false},
		{"enrolled windows (live)", map[string]any{"mdm": enrolledWindows}, true, false},
		{"internal vendor, no evidence", map[string]any{"mdm": undecided}, false, true},
		{"windows device id alone decides", map[string]any{"mdm": map[string]any{"vendor": "internal", "enrollmentType": "unknown",
			"internal": map[string]any{"windowsDeviceId": "0123"}}}, true, false},
		{"provider id alone decides", map[string]any{"mdm": map[string]any{"vendor": "internal", "enrollmentType": "unknown",
			"providerId": "JumpCloudMDM"}}, true, false},
		{"no mdm object", map[string]any{}, false, true},
		{"device id alone decides", map[string]any{"mdm": map[string]any{"vendor": "internal", "enrollmentType": "unknown",
			"internal": map[string]any{"deviceId": "6adb8d357ec0ff0001d101ea"}}}, true, false},
		{"known enrollment type alone decides", map[string]any{"mdm": map[string]any{"vendor": "internal", "enrollmentType": "user"}}, true, false},
	} {
		d := liveDeviceData(t, c.dev, nil, nil, nil, nil)
		if d.Status.MDMEnrolled != c.enrolled || d.Status.MDMUnknown != c.unknown {
			t.Errorf("%s: enrolled=%v unknown=%v, want %v/%v", c.name, d.Status.MDMEnrolled, d.Status.MDMUnknown, c.enrolled, c.unknown)
		}
	}
}

func TestFetchDeviceViewData_DiskShapes(t *testing.T) {
	// The live shape (probed 2026-12-02): physical disk, size as a string, no
	// free space. It must show, with no free figure and no warning.
	d := liveDeviceData(t, nil, nil, nil, nil, []map[string]any{
		{"collection_time": "2026-10-24T02:13:24Z", "description": "Disk drive", "disk_index": 0,
			"disk_size": "500107862016", "hardware_model": "NVMe SSD", "id": "1", "manufacturer": "(Standard disk drives)",
			"name": `\.\PHYSICALDRIVE0`, "partitions": 3, "pnp_device_id": "x", "serial": "s", "system_id": "d1", "type": "SCSI"},
	})
	disks := d.SystemInsights.Disks
	if len(disks) != 1 || disks[0].SizeBytes != 500107862016 || disks[0].FreeBytes != nil || disks[0].Type != "SCSI" {
		t.Errorf("live disk row = %+v", disks)
	}
	if d.SystemInsights.DisksUnavailable || hasWarning(d.Warnings, "disk_info") {
		t.Errorf("a live disk row is readable: %+v %v", d.SystemInsights, d.Warnings)
	}
	// A row that does carry free space keeps it (a real 0 is a full disk).
	d = liveDeviceData(t, nil, nil, nil, nil, []map[string]any{{"name": "/", "size": 100, "free": 0}})
	if f := d.SystemInsights.Disks[0].FreeBytes; f == nil || *f != 0 {
		t.Errorf("free 0 must be kept as a full disk, got %v", f)
	}
	// A row with no name and no usable size says nothing: counted and warned.
	d = liveDeviceData(t, nil, nil, nil, nil, []map[string]any{{"partitions": 3}})
	if len(d.SystemInsights.Disks) != 0 || !d.SystemInsights.DisksUnavailable || !hasWarning(d.Warnings, "disk_info") {
		t.Errorf("empty row: %+v %v", d.SystemInsights, d.Warnings)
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

// An association whose to.id is empty names no policy: counted and warned,
// not silently dropped.
func TestFetchDeviceViewData_AssociationWithEmptyIDIsUnreadable(t *testing.T) {
	d := liveDeviceData(t, nil, []map[string]any{{"to": map[string]any{"type": "policy", "id": ""}}}, nil, nil, nil)
	if !d.PoliciesUnavailable || !hasWarning(d.Warnings, "policies") {
		t.Errorf("empty to.id must be unreadable: policies_unavailable=%v warnings=%v", d.PoliciesUnavailable, d.Warnings)
	}
}
