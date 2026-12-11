package screen

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The Fields tab is a pure function of (entry, data, clock, width): the model
// below is built once per render from the raw object, every string in it is
// already sanitized, and layout only measures cells. Nothing here touches the
// terminal, the clock (it is injected) or the network.

type detailRowKind uint8

const (
	detailRowValue   detailRowKind = iota
	detailRowNull                  // present, JSON null
	detailRowMissing               // the API did not return the field at all
	detailRowHidden                // masked: a credential-like field, never shown
)

// detailRow is one key and its value lines. key and lines are sanitized.
type detailRow struct {
	key   string
	lines []string
	kind  detailRowKind
}

type detailSection struct {
	title string
	rows  []detailRow
}

// fieldGroups places known fields of an object type into the named sections.
// Anything the layout does not name lands in Raw, so no field is ever dropped.
type fieldGroups struct{ identity, status, security, attributes []string }

var groupLayout = fieldGroups{
	identity:   []string{"name", "description", "email", "type"},
	status:     []string{"membershipMethod", "memberQueryType", "memberSuggestionsNotify"},
	security:   []string{"posixGroups", "sambaEnabled"},
	attributes: []string{"attributes", "memberQuery", "memberQueryExemptions"},
}

var detailLayouts = map[string]fieldGroups{
	"users": {
		identity: []string{"username", "displayname", "email", "firstname", "middlename", "lastname", "department", "jobTitle",
			"company", "employeeType", "employeeIdentifier", "location", "costCenter", "description"},
		status: []string{"activated", "suspended", "account_locked", "account_locked_date", "state", "created", "lastLogin",
			"password_date", "password_expiration_date", "password_expired"},
		security:   []string{"totp_enabled", "enable_user_portal_multifactor", "mfa", "mfaEnrollment", "sudo", "passwordless_sudo", "ssh_keys"},
		attributes: []string{"attributes", "addresses", "phoneNumbers", "relationships", "tags"},
	},
	"devices": {
		identity: []string{"displayName", "hostname", "os", "osVersion", "osVersionDetail", "arch", "serialNumber", "templateName", "description", "remoteIP"},
		status:   []string{"active", "lastContact", "created", "agentVersion"},
		security: []string{"allowMultiFactorAuthentication", "allowPublicKeyAuthentication", "allowSshPasswordAuthentication",
			"allowSshRootLogin", "fde", "desktopCapable"},
		attributes: []string{"attributes", "tags", "networkInterfaces", "systemTimezone"},
	},
	"user-groups":   groupLayout,
	"device-groups": groupLayout,
}

// maskedWords mark credential-like field names. Display only: writes never rely
// on name heuristics (see session.NewAction's sensitive paths).
var maskedWords = []string{"password", "passwd", "secret", "token", "private", "credential", "apikey", "api_key", "recovery"}

// maskExempt names that contain a masked word but are metadata, not secrets.
var maskExempt = []string{"_date", "date", "_expiry", "expiration", "expired", "_enabled", "_required"}

func maskedKey(k string) bool {
	l := strings.ToLower(k)
	for _, e := range maskExempt {
		if strings.HasSuffix(l, e) {
			return false
		}
	}
	for _, w := range maskedWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// maskJSON replaces the value of every masked key, at any depth.
func maskJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if maskedKey(k) && x != nil {
				if _, isBool := x.(bool); !isBool {
					t[k] = "[hidden]"
					continue
				}
			}
			t[k] = maskJSON(x)
		}
	case []any:
		for i := range t {
			t[i] = maskJSON(t[i])
		}
	}
	return v
}

// relTime is "5m ago" or "in 3d". Calendar-free on purpose: a month is 30 days.
func relTime(now, t time.Time) string {
	d := now.Sub(t)
	future := d < 0
	if future {
		d = -d
	}
	var s string
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		s = fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		s = fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 60*24*time.Hour:
		s = fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d < 365*24*time.Hour:
		s = fmt.Sprintf("%dmo", int(d/(30*24*time.Hour)))
	default:
		s = fmt.Sprintf("%dy", int(d/(365*24*time.Hour)))
	}
	if future {
		return "in " + s
	}
	return s + " ago"
}

// stampText is relative plus absolute: "3d ago (2024-01-02 03:04:05 UTC)".
func stampText(now, t time.Time) string {
	return relTime(now, t) + " (" + t.UTC().Format("2006-01-02 15:04:05") + " UTC)"
}

func parseStamp(s string) (time.Time, bool) {
	if len(s) < 20 {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// valueLines formats one JSON value as sanitized display lines (at least one).
// A zero now disables relative timestamps. Every line has passed through safe,
// so callers may style and print it directly.
func valueLines(key string, raw json.RawMessage, now time.Time) ([]string, detailRowKind) {
	if len(raw) == 0 || string(raw) == "null" {
		return []string{"null"}, detailRowNull
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return []string{safe(string(raw))}, detailRowValue
	}
	switch t := v.(type) {
	case bool:
		if t {
			return []string{"true"}, detailRowValue
		}
		return []string{"false"}, detailRowValue
	case float64:
		var n json.Number
		_ = json.Unmarshal(raw, &n)
		return []string{safe(n.String())}, detailRowValue
	}
	if maskedKey(key) {
		return []string{"[hidden]"}, detailRowHidden
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return []string{"(empty)"}, detailRowNull
		}
		if ts, ok := parseStamp(t); ok && !now.IsZero() {
			return []string{stampText(now, ts)}, detailRowValue
		}
		var out []string
		for _, l := range strings.Split(t, "\n") {
			out = append(out, safe(l))
		}
		return out, detailRowValue
	}
	b, err := json.MarshalIndent(maskJSON(v), "", "  ")
	if err != nil {
		return []string{safe(string(raw))}, detailRowValue
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		out = append(out, safe(l))
	}
	return out, detailRowValue
}

// formatDetailValue formats a JSON value for display. The result is sanitized
// line by line, so it may contain "\n" only as layout, never as data.
func formatDetailValue(v json.RawMessage) string {
	lines, _ := valueLines("", v, time.Time{})
	return strings.Join(lines, "\n")
}

// isIDKey reports a field that only repeats the object's own ID, which the
// header already shows.
func isIDKey(k string, raw json.RawMessage, id string) bool {
	if k != "_id" && k != "id" && k != "objectId" {
		return false
	}
	var s string
	return json.Unmarshal(raw, &s) == nil && s == id
}

// buildFields arranges an object into sections. hidden counts the rows that
// all would add (schema fields the API did not return), so the "all fields"
// key is offered only when it reveals something.
func buildFields(key string, sc schema.ResourceSchema, id string, data json.RawMessage, all bool, now time.Time) (secs []detailSection, hidden int, err error) {
	var obj map[string]json.RawMessage
	if err = json.Unmarshal(data, &obj); err != nil {
		return nil, 0, err
	}
	known := map[string]bool{}
	for _, f := range sc.Fields {
		known[f.Name] = true
	}
	used := map[string]bool{}
	row := func(k string) detailRow {
		used[k] = true
		lines, kind := valueLines(k, obj[k], now)
		return detailRow{key: safe(k), lines: lines, kind: kind}
	}
	missing := func(k string) detailRow {
		return detailRow{key: safe(k), lines: []string{"not returned"}, kind: detailRowMissing}
	}
	pick := func(title string, keys []string) {
		var rows []detailRow
		for _, k := range keys {
			raw, ok := obj[k]
			used[k] = true
			switch {
			case !ok && !known[k]: // a layout name the schema does not promise: not worth a row
			case !ok && all:
				rows = append(rows, missing(k))
			case !ok:
				hidden++
			case !isIDKey(k, raw, id):
				rows = append(rows, row(k))
			}
		}
		if len(rows) > 0 {
			secs = append(secs, detailSection{title: title, rows: rows})
		}
	}
	rest := func() []string {
		var ks []string
		for k, raw := range obj {
			if !used[k] && !isIDKey(k, raw, id) {
				ks = append(ks, k)
			}
		}
		sort.Strings(ks)
		return ks
	}

	if g, ok := detailLayouts[key]; ok {
		pick("Identity", g.identity)
		pick("Status", g.status)
		pick("Security", g.security)
		pick("Attributes", g.attributes)
		var rows []detailRow
		for _, k := range rest() {
			rows = append(rows, row(k))
		}
		if len(rows) > 0 {
			secs = append(secs, detailSection{title: "Raw", rows: rows})
		}
		return secs, hidden, nil
	}

	// Unknown shape: schema default fields first, then the rest alphabetically.
	var rows []detailRow
	for _, k := range sc.DefaultFields {
		if raw, ok := obj[k]; ok && !used[k] && !isIDKey(k, raw, id) {
			rows = append(rows, row(k))
		}
	}
	for _, k := range rest() {
		rows = append(rows, row(k))
	}
	for _, f := range sc.Fields {
		if _, ok := obj[f.Name]; ok || used[f.Name] {
			continue
		}
		if all {
			rows = append(rows, missing(f.Name))
		} else {
			hidden++
		}
	}
	if len(rows) > 0 {
		secs = append(secs, detailSection{rows: rows})
	}
	return secs, hidden, nil
}

func ellipsis() string {
	if style.Glyphs().Focus == ">" {
		return "..."
	}
	return "\u2026"
}

// cellTrunc cuts s to at most w cells.
func cellTrunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	if w <= 3 {
		return ansi.Truncate(s, w, "")
	}
	return ansi.Truncate(s, w, ellipsis())
}

// wrapCells breaks s into lines of at most w cells, preferring word breaks and
// hard-breaking anything longer (CJK and long IDs included).
func wrapCells(s string, w int) []string {
	if w < 1 {
		w = 1
	}
	if lipgloss.Width(s) <= w {
		return []string{s}
	}
	return strings.Split(ansi.Wrap(s, w, ""), "\n")
}

func detailRowStyle(k detailRowKind) lipgloss.Style {
	if k == detailRowValue {
		return style.FieldValue
	}
	return style.DimRow
}

// stackedBelow is the width under which a key gets its own line and the value
// wraps beneath it: a key column would leave too little room for the value.
const stackedBelow = 44

// renderSections lays the sections out to width cells. Values wrap under their
// value origin (aligned layout) or under their key (stacked layout).
func renderSections(secs []detailSection, width int) []string {
	if width < 8 {
		width = 8
	}
	keyW := 0
	for _, s := range secs {
		for _, r := range s.rows {
			keyW = max(keyW, lipgloss.Width(r.key))
		}
	}
	keyW = min(keyW, min(24, width/3))
	stacked := width < stackedBelow
	var out []string
	for i, s := range secs {
		if i > 0 {
			out = append(out, "")
		}
		if s.title != "" {
			out = append(out, style.Subtitle.Render(cellTrunc(s.title, width)))
		}
		for _, r := range s.rows {
			vs := detailRowStyle(r.kind)
			if stacked {
				out = append(out, style.FieldKey.Render(cellTrunc(r.key, width)))
				for _, l := range r.lines {
					for _, w := range wrapCells(l, width-2) {
						out = append(out, "  "+vs.Render(w))
					}
				}
				continue
			}
			key := cellTrunc(r.key, keyW)
			pad := strings.Repeat(" ", max(0, keyW-lipgloss.Width(key)))
			valW := width - keyW - 2
			first := true
			for _, l := range r.lines {
				for _, w := range wrapCells(l, valW) {
					if first {
						out = append(out, style.FieldKey.Render(key)+pad+"  "+vs.Render(w))
						first = false
					} else {
						out = append(out, strings.Repeat(" ", keyW+2)+vs.Render(w))
					}
				}
			}
		}
	}
	return out
}

// statusOf is the one-word status for the header, or "" when the object has
// none: an absent status is not invented.
func statusOf(key string, data json.RawMessage) string {
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) != nil {
		return ""
	}
	flag := func(k string) (v, ok bool) {
		raw, present := obj[k]
		if !present || json.Unmarshal(raw, &v) != nil {
			return false, false
		}
		return v, true
	}
	str := func(k string) string {
		var s string
		if json.Unmarshal(obj[k], &s) != nil {
			return ""
		}
		return safe(s)
	}
	switch key {
	case "users":
		if v, ok := flag("suspended"); ok && v {
			return "Suspended"
		}
		if v, ok := flag("account_locked"); ok && v {
			return "Locked"
		}
		if v, ok := flag("activated"); ok && !v {
			return "Not activated"
		}
		if _, ok := flag("activated"); ok {
			return "Active"
		}
	case "devices":
		if v, ok := flag("active"); ok {
			if v {
				return "Active"
			}
			return "Inactive"
		}
	}
	for _, k := range []string{"status", "state"} {
		if s := str(k); s != "" {
			return s
		}
	}
	return ""
}

// singular turns a plural display name ("User Groups") into its singular
// ("User Group"). Good enough for labels; never used as an identifier.
func singular(display, fallback string) string {
	s := strings.TrimSpace(display)
	if s == "" {
		s = fallback
	}
	switch {
	case strings.HasSuffix(s, "ies"):
		s = strings.TrimSuffix(s, "ies") + "y"
	case strings.HasSuffix(s, "sses"):
		s = strings.TrimSuffix(s, "es")
	case strings.HasSuffix(s, "ss"):
	case strings.HasSuffix(s, "s"):
		s = strings.TrimSuffix(s, "s")
	}
	return safe(s)
}
