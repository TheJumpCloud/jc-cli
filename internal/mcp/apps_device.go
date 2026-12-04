package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/resolve"
	"github.com/TheJumpCloud/jc-cli/internal/usergroups"
)

//go:embed apps_html/device.html
var deviceHTML string

const (
	deviceViewResourceURI = "ui://jc/device"

	// Cap on recent events fetched per device to keep the payload bounded.
	// Mirrors user_view's 50 — enough for a useful activity timeline
	// without dragging the call.
	deviceViewRecentEventsLimit = 50

	// Cap on rows pulled from each system-insights table for the snapshot.
	// Disks and logged-in users rarely exceed single digits in practice;
	// 10 keeps the UI scannable and the payload small.
	deviceViewInsightsRowLimit = 10
)

// deviceViewArgs is the tool input. Single required field; the device
// identifier accepts hostname, displayName, or 24-char hex ID — same
// surface as `jc devices get`.
type deviceViewArgs struct {
	// Device is the JumpCloud device to inspect: hostname, displayName,
	// or 24-char hex ID.
	Device string `json:"device" jsonschema:"JumpCloud device to inspect (hostname, displayName, or 24-char hex ID)."`
}

// deviceViewData is the JSON payload pushed to the device.html iframe.
// Mirrors the user_view shape: a header section, structured slices for
// per-card UI, and a Warnings list when a sub-fetch failed but the
// overall view is still useful.
type deviceViewData struct {
	Device   deviceHeader     `json:"device"`
	Status   deviceStatusSnap `json:"status"`
	Groups   []usergroups.Ref `json:"groups"`
	Policies []policyRef      `json:"policies"`
	// PoliciesUnavailable: the association fetch failed or no association
	// could be read, so an empty Policies means "unknown", not "none applied".
	PoliciesUnavailable bool `json:"policies_unavailable,omitempty"`
	// GroupsUnavailable: the group lookup failed, so an empty Groups means
	// "unknown", not "no memberships".
	GroupsUnavailable bool              `json:"groups_unavailable,omitempty"`
	SystemInsights    *deviceInsights   `json:"system_insights,omitempty"`
	RecentEvents      []json.RawMessage `json:"recent_events"`
	// RecentEventsUnavailable: the events query failed, so an empty
	// RecentEvents means "unknown", not "no activity".
	RecentEventsUnavailable bool     `json:"recent_events_unavailable,omitempty"`
	Warnings                []string `json:"warnings,omitempty"`
}

type deviceHeader struct {
	ID           string `json:"id"`
	DisplayName  string `json:"display_name,omitempty"`
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	OSVersion    string `json:"os_version,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	LastContact  string `json:"last_contact,omitempty"`
	AgentVersion string `json:"agent_version,omitempty"`
	Created      string `json:"created,omitempty"`
}

type deviceStatusSnap struct {
	Active bool `json:"active"`
	// Connectivity bucket: online (<1h), recent (<24h), stale (<7d), offline,
	// or unknown when lastContact is present but does not parse.
	// Mirrors aggregateDeviceStats in apps.go so the dashboard and
	// device_view agree on what "online" means.
	Connectivity string `json:"connectivity"`
	FDEEnabled   bool   `json:"fde_enabled"`
	MDMEnrolled  bool   `json:"mdm_enrolled"`
	// MDMUnknown is set when enrolment can't be told from the device's
	// `mdm` object (absent, or a vendor without an MDM device id or a known
	// enrollment type); see mdmEnrollment.
	MDMUnknown bool `json:"mdm_unknown,omitempty"`
}

type policyRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// NameUnavailable: the policy catalog had unreadable records and this
	// policy's name was not among the readable ones, so an empty Name means
	// "unknown", not "unnamed".
	NameUnavailable bool `json:"name_unavailable,omitempty"`
}

type deviceInsights struct {
	// UptimeSeconds is the OS-reported uptime; the UI formats it as
	// "Nd Nh". Zero means the systeminsights row didn't materialize on
	// this device (agent down, table unsupported, etc).
	UptimeSeconds int64                `json:"uptime_seconds,omitempty"`
	LoggedInUsers []deviceInsightsUser `json:"logged_in_users,omitempty"`
	Disks         []deviceInsightsDisk `json:"disks,omitempty"`
	// Set when the table's fetch failed or no row could be read: the value
	// is unknown, not empty/zero.
	LoggedInUsersUnavailable bool `json:"logged_in_users_unavailable,omitempty"`
	UptimeUnavailable        bool `json:"uptime_unavailable,omitempty"`
	DisksUnavailable         bool `json:"disks_unavailable,omitempty"`
}

type deviceInsightsUser struct {
	User string `json:"user"`
	Type string `json:"type,omitempty"`
	// Time is the login epoch (seconds) as text; empty when absent.
	Time string `json:"time,omitempty"`
	Host string `json:"host,omitempty"`
}

type deviceInsightsDisk struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`
	Mountpoint string `json:"mountpoint,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	// FreeBytes is nil when the row carries no free-space figure, which is
	// the live disk_info shape (physical disks: no free space at all). The
	// page then shows no Free/Usage rather than a 0 B "full" disk. A real 0
	// (a full disk) is a non-nil pointer to 0.
	FreeBytes *int64 `json:"free_bytes,omitempty"`
}

// mdmObject is the live `mdm` object on a device record.
type mdmObject struct {
	Vendor         string `json:"vendor"`
	EnrollmentType string `json:"enrollmentType"`
	ProviderID     string `json:"providerId"`
	Internal       struct {
		DeviceID        string `json:"deviceId"`
		WindowsDeviceID string `json:"windowsDeviceId"`
	} `json:"internal"`
}

// isSessionType reports whether a logged_in_users row type is a user
// session. osquery also reports boot_time, dead, login, runlevel, init and
// shutdown records, which carry no username.
func isSessionType(t string) bool {
	return t == "" || t == "user" || t == "active"
}

// mdmEnrollment maps the live `mdm` object to (enrolled, unknown). Observed
// 2026-12-02 on 10 devices:
//   - enrolled Macs: vendor "internal", internal.deviceId, enrollmentType "device";
//   - enrolled Windows: vendor "internal", providerId "JumpCloudMDM",
//     internal.windowsDeviceId, enrollmentType "unknown";
//   - an unmanaged Windows device: vendor "none".
//
// A vendor with none of the enrolment evidence is reported as unknown rather
// than guessed.
func mdmEnrollment(m *mdmObject) (enrolled, unknown bool) {
	switch {
	case m == nil:
		return false, true
	case m.Vendor == "" || m.Vendor == "none":
		return false, false
	case m.Internal.DeviceID != "" || m.Internal.WindowsDeviceID != "" || m.ProviderID != "" ||
		(m.EnrollmentType != "" && m.EnrollmentType != "unknown"):
		return true, false
	default:
		return false, true
	}
}

// fetchDeviceViewData runs the parallel API calls behind device_view and
// aggregates them into a single payload. Same best-effort contract as
// fetchUserViewData: a transient failure on a sub-fetch lands as a
// Warning rather than blocking the whole view.
func fetchDeviceViewData(ctx context.Context, args deviceViewArgs) (*deviceViewData, error) {
	if args.Device == "" {
		return nil, fmt.Errorf("device is required")
	}

	v1, err := newV1ClientFunc()
	if err != nil {
		return nil, fmt.Errorf("v1 client: %w", err)
	}

	// Resolve identifier first — every subsequent call needs the ID.
	id, err := resolveV1(ctx, v1, args.Device, resolve.DeviceConfig)
	if err != nil {
		return nil, fmt.Errorf("resolving device %q: %w", args.Device, err)
	}

	// Fetch device detail synchronously before fanning out so the
	// connectivity bucket calculation has the canonical lastContact —
	// matches the user_view "fetch detail first, then fan out" pattern.
	rawDev, err := v1.Get(ctx, "/systems/"+id)
	if err != nil {
		return nil, fmt.Errorf("fetching device %q: %w", args.Device, err)
	}
	var d struct {
		ID           string `json:"_id"`
		DisplayName  string `json:"displayName"`
		Hostname     string `json:"hostname"`
		OS           string `json:"os"`
		OSVersion    string `json:"version"`
		SerialNumber string `json:"serialNumber"`
		LastContact  string `json:"lastContact"`
		AgentVersion string `json:"agentVersion"`
		Created      string `json:"created"`
		Active       bool   `json:"active"`
		// FDE / MDM signals vary by platform. The most reliable
		// cross-platform proxy is the boolean `fde.active` on macOS
		// and `allowMultiFactorAuthentication` on the device. We read
		// both into a single status flag below.
		FDE struct {
			Active bool `json:"active"`
		} `json:"fde"`
		// Live shape (probed 2026-12-02 on 10 devices): a top-level `mdm`
		// object {vendor, enrollmentType, userApproved, dep, profileIdentifier,
		// providerId, lostModeStatus, internal{deviceId}}. There is no
		// enrolled/provisioned flag; mdmEnrollment decides from these.
		MDM *mdmObject `json:"mdm"`
	}
	if err := json.Unmarshal(rawDev, &d); err != nil {
		return nil, fmt.Errorf("parsing device %q: %w", args.Device, err)
	}

	now := nowFunc()
	connectivity := connectivityBucket(d.LastContact, now)

	var (
		mu       sync.Mutex
		data     deviceViewData
		warnings []string
	)
	addWarning := func(msg string) {
		mu.Lock()
		warnings = append(warnings, msg)
		mu.Unlock()
	}
	// setUnavailable flags a section whose fetch failed, so the page says
	// "Unavailable" instead of rendering the empty-state text.
	setUnavailable := func(f func()) {
		mu.Lock()
		f()
		mu.Unlock()
	}
	if connectivity == "unknown" {
		addWarning("status: the device's last-contact time could not be parsed; connectivity is unknown")
	}

	data.Device = deviceHeader{
		ID:           d.ID,
		DisplayName:  d.DisplayName,
		Hostname:     d.Hostname,
		OS:           d.OS,
		OSVersion:    d.OSVersion,
		SerialNumber: d.SerialNumber,
		LastContact:  d.LastContact,
		AgentVersion: d.AgentVersion,
		Created:      d.Created,
	}
	data.Status = deviceStatusSnap{
		Active:       d.Active,
		Connectivity: connectivity,
		FDEEnabled:   d.FDE.Active,
	}
	data.Status.MDMEnrolled, data.Status.MDMUnknown = mdmEnrollment(d.MDM)

	var wg sync.WaitGroup

	// Group memberships via V2: device → user_group / system_group.
	// The /memberof endpoint mirrors the user_view pattern and returns
	// both kinds of groups the device belongs to.
	wg.Add(1)
	go func() {
		defer wg.Done()
		v2, err := newV2ClientFunc()
		if err != nil {
			addWarning(fmt.Sprintf("v2 client: %v", err))
			setUnavailable(func() { data.GroupsUnavailable = true })
			return
		}
		groups, gerr := usergroups.Resolve(ctx, v2, usergroups.DeviceMemberOfPath(id), addWarning)
		if gerr != nil {
			// Warn and leave the section empty, matching every other
			// section in this view: one failed lookup must not fail the
			// whole record.
			addWarning(gerr.Error())
			setUnavailable(func() { data.GroupsUnavailable = true })
			return
		}
		// Resolve returns a nil slice with a nil error only when the
		// membership list itself could not be fetched (it has already warned);
		// a successful empty lookup is a non-nil empty slice.
		mu.Lock()
		data.GroupsUnavailable = groups == nil
		data.Groups = groups
		mu.Unlock()
	}()

	// Applied policies via V2 graph associations + name lookup. Two
	// calls: first the association list (just IDs), then resolve the
	// IDs to names via a single /policies fetch and join in memory.
	// N+1 GETs would be cleaner per-policy but quickly hostile on
	// orgs with dozens of policies.
	wg.Add(1)
	go func() {
		defer wg.Done()
		v2, err := newV2ClientFunc()
		if err != nil {
			addWarning(fmt.Sprintf("v2 client: %v", err))
			setUnavailable(func() { data.PoliciesUnavailable = true })
			return
		}
		assocs, err := v2.ListAll(ctx, "/systems/"+id+"/associations?targets=policy", api.V2ListOptions{})
		if err != nil {
			addWarning(fmt.Sprintf("policies (associations): %v", err))
			setUnavailable(func() { data.PoliciesUnavailable = true })
			return
		}
		policyIDs := make([]string, 0, len(assocs.Data))
		unreadableAssocs := 0
		for _, raw := range assocs.Data {
			var a struct {
				To *struct {
					ID string `json:"id"`
				} `json:"to"`
			}
			// A record without `to.id` is unreadable (shape drift), not
			// "not a policy".
			if err := json.Unmarshal(raw, &a); err != nil || a.To == nil || a.To.ID == "" {
				unreadableAssocs++
				continue
			}
			policyIDs = append(policyIDs, a.To.ID)
		}
		if w := unreadableWarning("policies", unreadableAssocs, len(assocs.Data), "the policy list is incomplete and a bound policy may be missing"); w != "" {
			addWarning(w)
		}
		if len(policyIDs) == 0 {
			if unreadableAssocs > 0 {
				// Nothing readable: "No policies applied" would be a
				// false negative.
				mu.Lock()
				data.PoliciesUnavailable = true
				mu.Unlock()
			}
			return
		}

		// Pull the full policy catalog once, build an ID→name map.
		// Cheaper than N parallel GETs and avoids hammering the API.
		all, err := v2.ListAll(ctx, "/policies", api.V2ListOptions{})
		if err != nil {
			// Fall back to id-only refs so the UI still shows the
			// count and IDs even though the names are missing.
			refs := make([]policyRef, 0, len(policyIDs))
			for _, pid := range policyIDs {
				refs = append(refs, policyRef{ID: pid, NameUnavailable: true})
			}
			addWarning(fmt.Sprintf("policy names: %v", err))
			mu.Lock()
			data.Policies = refs
			mu.Unlock()
			return
		}
		nameByID := make(map[string]string, len(all.Data))
		unreadableNames := 0
		for _, raw := range all.Data {
			var p struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				unreadableNames++
				continue
			}
			nameByID[p.ID] = p.Name
		}
		if unreadableNames > 0 {
			addWarning(fmt.Sprintf("policy names: names for %d of %d policies could not be read", unreadableNames, len(all.Data)))
		}
		refs := make([]policyRef, 0, len(policyIDs))
		for _, pid := range policyIDs {
			_, found := nameByID[pid]
			refs = append(refs, policyRef{ID: pid, Name: nameByID[pid], NameUnavailable: !found && unreadableNames > 0})
		}
		sort.Slice(refs, func(i, j int) bool {
			// Empty names sort last so named policies surface first.
			if (refs[i].Name == "") != (refs[j].Name == "") {
				return refs[i].Name != ""
			}
			return refs[i].Name < refs[j].Name
		})
		mu.Lock()
		data.Policies = refs
		mu.Unlock()
	}()

	// System insights snapshot: uptime, logged-in users, disk info.
	// All three queries use the V2 client with a system_id filter; rows
	// are bounded by deviceViewInsightsRowLimit so a misbehaving table
	// can't bloat the payload.
	wg.Add(1)
	go func() {
		defer wg.Done()
		insights := &deviceInsights{}
		v2, err := newV2ClientFunc()
		if err != nil {
			addWarning(fmt.Sprintf("v2 client: %v", err))
			insights.UptimeUnavailable = true
			insights.LoggedInUsersUnavailable = true
			insights.DisksUnavailable = true
			setUnavailable(func() { data.SystemInsights = insights })
			return
		}

		// Uptime: one row per device, but still ListAll'd so the
		// filter+sort plumbing matches.
		up, err := v2.ListAll(ctx, "/systeminsights/uptime", api.V2ListOptions{
			Filter: []string{"system_id:eq:" + id},
			Limit:  1,
		})
		if err != nil {
			addWarning(fmt.Sprintf("uptime: %v", err))
			insights.UptimeUnavailable = true
		} else if len(up.Data) > 0 {
			if secs, ok := parseUptimeSeconds(up.Data[0]); ok {
				insights.UptimeSeconds = secs
			} else {
				addWarning("uptime: the uptime record could not be read")
				insights.UptimeUnavailable = true
			}
		}

		liu, err := v2.ListAll(ctx, "/systeminsights/logged_in_users", api.V2ListOptions{
			Filter: []string{"system_id:eq:" + id},
			Limit:  deviceViewInsightsRowLimit,
		})
		if err != nil {
			addWarning(fmt.Sprintf("logged_in_users: %v", err))
			insights.LoggedInUsersUnavailable = true
		} else {
			unreadable := 0
			for _, raw := range liu.Data {
				var u struct {
					// Live shape (probed 2026-12-01/02, 10 devices): username,
					// type, time (int epoch), host, tty, pid. macOS also
					// returns type "boot_time" and "dead" rows with an empty
					// username: they are not sessions, so they are skipped,
					// not counted as unreadable.
					Username string      `json:"username"`
					Type     string      `json:"type"`
					Time     json.Number `json:"time"`
					Host     string      `json:"host"`
				}
				if err := json.Unmarshal(raw, &u); err != nil {
					unreadable++
					continue
				}
				if u.Username == "" {
					if !isSessionType(u.Type) {
						continue // boot_time, dead, ...: a record, not a login
					}
					unreadable++ // a session row with no user is drift
					continue
				}
				insights.LoggedInUsers = append(insights.LoggedInUsers, deviceInsightsUser{
					User: u.Username, Type: u.Type, Time: u.Time.String(), Host: u.Host,
				})
			}
			if w := unreadableWarning("logged_in_users", unreadable, len(liu.Data), "the login list is incomplete"); w != "" {
				addWarning(w)
			}
			insights.LoggedInUsersUnavailable = unreadable > 0 && len(insights.LoggedInUsers) == 0
		}

		di, err := v2.ListAll(ctx, "/systeminsights/disk_info", api.V2ListOptions{
			Filter: []string{"system_id:eq:" + id},
			Limit:  deviceViewInsightsRowLimit,
		})
		if err != nil {
			addWarning(fmt.Sprintf("disk_info: %v", err))
			insights.DisksUnavailable = true
		} else {
			unreadable := 0
			for _, raw := range di.Data {
				var row struct {
					// Live shape (probed 2026-12-02, 3 devices): physical
					// disks {name, disk_size (string), type, manufacturer,
					// partitions, ...}; no free space and no mount point.
					// size/free/free_space/mountpoint are still read if a
					// row has them.
					Name       string     `json:"name"`
					Type       string     `json:"type"`
					Mountpoint string     `json:"mountpoint"`
					Size       *flexInt64 `json:"size"`
					DiskSize   *flexInt64 `json:"disk_size"`
					Free       *flexInt64 `json:"free"`
					FreeSpace  *flexInt64 `json:"free_space"`
				}
				if err := json.Unmarshal(raw, &row); err != nil {
					unreadable++
					continue
				}
				size, free := row.DiskSize, row.FreeSpace
				if size == nil {
					size = row.Size
				}
				if free == nil {
					free = row.Free
				}
				// A row with neither a name nor a usable size says nothing.
				if (size == nil || *size <= 0) && row.Name == "" && row.Mountpoint == "" {
					unreadable++
					continue
				}
				disk := deviceInsightsDisk{Name: row.Name, Type: row.Type, Mountpoint: row.Mountpoint}
				if size != nil && *size > 0 {
					disk.SizeBytes = int64(*size)
				}
				if free != nil {
					f := int64(*free)
					disk.FreeBytes = &f
				}
				insights.Disks = append(insights.Disks, disk)
			}
			if w := unreadableWarning("disk_info", unreadable, len(di.Data), "the disk list is incomplete"); w != "" {
				addWarning(w)
			}
			insights.DisksUnavailable = unreadable > 0 && len(insights.Disks) == 0
		}

		// Only set the field if a sub-query returned data or a part of it is
		// flagged unavailable (fetch failed or unreadable); nil means nothing
		// was collected, which the page reports as such.
		if insights.UptimeSeconds > 0 || len(insights.LoggedInUsers) > 0 || len(insights.Disks) > 0 ||
			insights.LoggedInUsersUnavailable || insights.DisksUnavailable || insights.UptimeUnavailable {
			mu.Lock()
			data.SystemInsights = insights
			mu.Unlock()
		}
	}()

	// Recent insights events: last 30d, filtered to this device.
	// Filter shape is a best-effort guess at JumpCloud's event schema —
	// `system.id` is the canonical field for system-as-resource in
	// Directory Insights events. If a real-org query returns empty,
	// the iframe shows "no recent activity" and the filter can be tuned in
	// a follow-up without changing the UI contract. A failed query is
	// flagged RecentEventsUnavailable instead, so it never reads as "none".
	wg.Add(1)
	go func() {
		defer wg.Done()
		ic, err := newInsightsClientFunc()
		if err != nil {
			addWarning(fmt.Sprintf("insights client: %v", err))
			setUnavailable(func() { data.RecentEventsUnavailable = true })
			return
		}
		now := nowFunc().UTC()
		query := api.InsightsQuery{
			Service:   "all",
			StartTime: now.Add(-30 * 24 * time.Hour).Format(time.RFC3339),
			EndTime:   now.Format(time.RFC3339),
			SearchTermFilter: map[string]any{
				"system.id": id,
			},
		}
		result, err := ic.QueryEvents(ctx, query, api.InsightsQueryOptions{
			Limit: deviceViewRecentEventsLimit,
			Sort:  "-timestamp",
		})
		if err != nil {
			addWarning(fmt.Sprintf("recent events: %v", err))
			setUnavailable(func() { data.RecentEventsUnavailable = true })
			return
		}
		mu.Lock()
		data.RecentEvents = result.Data
		mu.Unlock()
	}()

	wg.Wait()

	if len(warnings) > 0 {
		data.Warnings = warnings
	}

	// Header must have populated from the synchronous fetch; if it
	// somehow didn't, surface that as an error rather than an empty
	// card. The aggregate-best-effort rule applies to *sub-fetches*,
	// not the core record.
	if data.Device.ID == "" && data.Device.Hostname == "" {
		return nil, fmt.Errorf("could not fetch device %q: %s", args.Device, strings.Join(warnings, "; "))
	}

	return &data, nil
}

// connectivityBucket maps a device's last-contact timestamp to one of
// the four buckets the dashboard already uses, or "unknown" when the
// timestamp is present but unparsable (the dashboard counts those in
// BadLastContact). Centralized here (rather
// than reaching into apps.go) so the function stays self-contained and
// the buckets can drift independently if device_view ever wants
// different thresholds.
func connectivityBucket(lastContact string, now time.Time) string {
	if lastContact == "" {
		return "offline"
	}
	t, err := time.Parse(time.RFC3339, lastContact)
	if err != nil {
		// Present but unparsable is drift, not evidence of "offline".
		return "unknown"
	}
	age := now.Sub(t)
	switch {
	case age < time.Hour:
		return "online"
	case age < 24*time.Hour:
		return "recent"
	case age < 7*24*time.Hour:
		return "stale"
	default:
		return "offline"
	}
}

// registerDeviceView wires the device_view MCP App: typed tool + ui://
// resource. Mirrors registerUserView; lives outside appSpecs because the
// tool takes typed input.
func (s *Server) registerDeviceView() {
	registerTypedAppTool(s, typedAppSpec[deviceViewArgs]{
		Name: "device_view",
		Description: "Show an interactive JumpCloud device inventory view: header (hostname, OS+version, serial, last contact, agent version), " +
			"TIMESTAMP PRECISION: created here comes from GET /systems/{id}, which returns whole seconds (2024-05-14T03:31:31.000Z). devices_search returns the SAME field on the SAME device with milliseconds (…31.286Z) — a JumpCloud inconsistency between two of its own endpoints, not a truncation by jc, verified by comparing both raw responses. Do not correlate this value against Directory Insights events, which carry millisecond precision; use devices_search when exact ordering matters. " +
			"Field names here are snake_case: this is a jc-shaped projection, not an API passthrough. The passthrough tools (devices_search, users_get, users_search) return JumpCloud's own camelCase (displayName, serialNumber, lastContact) for the same facts. That split is deliberate — camelCase means the API said it, snake_case means jc composed it — but it does mean the same fact is spelled two ways depending on which tool you asked. " +
			"status badges (online/recent/stale/offline, or unknown when the last-contact time can't be read; FDE, MDM), group memberships, applied policies, a system-insights snapshot " +
			"(uptime, logged-in users, disks), and recent Directory Insights events for the device. " +
			"Required input: device (hostname, displayName, or 24-char hex ID). " +
			"Renders as a rich inventory panel in MCP App-capable hosts; returns the same data as JSON when rendering isn't supported.",
		ResourceURI:         deviceViewResourceURI,
		ResourceName:        "Device Inventory App",
		ResourceDescription: "Interactive JumpCloud device inventory (status, groups, policies, system insights, recent events)",
		HTML:                deviceHTML,
		Handler: func(ctx context.Context, args deviceViewArgs) (any, error) {
			return fetchDeviceViewData(ctx, args)
		},
	})
}

// parseUptimeSeconds reads a systeminsights uptime row. Live shape (probed
// 2026-12-01): total_seconds is a string ("123456") next to int days, hours,
// minutes and seconds. A number is accepted too, and the parts are the
// fallback when total_seconds is absent. ok is false when neither yields a
// value.
func parseUptimeSeconds(raw json.RawMessage) (int64, bool) {
	var row struct {
		TotalSeconds json.Number `json:"total_seconds"`
		Days         *int64      `json:"days"`
		Hours        *int64      `json:"hours"`
		Minutes      *int64      `json:"minutes"`
		Seconds      *int64      `json:"seconds"`
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		return 0, false
	}
	if row.TotalSeconds != "" {
		n, err := row.TotalSeconds.Int64()
		if err != nil || n < 0 {
			return 0, false
		}
		return n, true
	}
	if row.Days == nil && row.Hours == nil && row.Minutes == nil && row.Seconds == nil {
		return 0, false
	}
	var total int64
	for i, p := range []*int64{row.Days, row.Hours, row.Minutes, row.Seconds} {
		if p != nil {
			total += *p * []int64{86400, 3600, 60, 1}[i]
		}
	}
	return total, true
}

// flexInt64 decodes a JSON number or a numeric string (the systeminsights
// tables return int64 columns as strings).
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	v, err := n.Int64()
	if err != nil {
		return err
	}
	*f = flexInt64(v)
	return nil
}
