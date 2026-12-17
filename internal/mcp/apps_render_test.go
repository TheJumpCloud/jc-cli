package mcp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The MCP App pages are checked by running their real page script against a
// minimal DOM in node: what a section SHOWS (its text, and whether CSS
// leaves it visible) when records are unreadable or a fetch failed. Asserting
// on view data alone missed that #warnings stayed hidden on three pages, and
// that pages printed "none" or 0 next to an "unavailable" warning.
const appRenderHarness = `
const fs = require('fs');
const [html, dataFile, scenarioFile] = process.argv.slice(2);
const src = fs.readFileSync(html, 'utf8');
const scripts = [...src.matchAll(/<script>([\s\S]*?)<\/script>/g)].map((m) => m[1]);
const page = scripts[scripts.length - 1];
const style = (src.match(/<style>([\s\S]*?)<\/style>/) || [, ''])[1];
// ids a stylesheet rule hides (also inside grouped selectors) until script
// sets display explicitly
const cssHidden = new Set();
for (const m of style.matchAll(/([^{}]+)\{([^}]*)\}/g)) {
  if (!/display:\s*none/.test(m[2])) continue;
  for (const sel of m[1].split(',')) {
    const id = sel.trim().match(/^#([\w-]+)$/);
    if (id) cssHidden.add(id[1]);
  }
}
// The static markup: each id's ancestor ids, and ids hidden by an inline
// style="display:none", so a hidden container hides everything inside it.
const ancestors = {};
const inlineHidden = new Set();
const markup = src.replace(/<script>[\s\S]*?<\/script>/g, '').replace(/<style>[\s\S]*?<\/style>/g, '');
const voidTags = new Set(['br', 'hr', 'img', 'input', 'meta', 'link', 'source', 'wbr', 'col', 'area', 'base', 'embed', 'param', 'track']);
const stack = [];
// attribute values may contain '>' when quoted
for (const m of markup.matchAll(/<(\/?)([a-zA-Z][\w-]*)((?:[^>"']|"[^"]*"|'[^']*')*?)(\/?)>/g)) {
  const [, close, tag, attrs, selfClose] = m;
  if (close) {
    for (let i = stack.length - 1; i >= 0; i--) if (stack[i].tag === tag) { stack.length = i; break; }
    continue;
  }
  const idm = attrs.match(/(?:^|\s)id="([^"]+)"/); // not data-id=
  if (idm) {
    ancestors[idm[1]] = stack.filter((e) => e.id).map((e) => e.id);
    if (/style="[^"]*display:\s*none/.test(attrs)) inlineHidden.add(idm[1]);
  }
  if (!voidTags.has(tag.toLowerCase()) && !selfClose) stack.push({ tag, id: idm ? idm[1] : null });
}

class Node {
  constructor(tag, id) { this.tag = tag; this.id = id || ''; this.children = []; this.parent = null;
    this._text = ''; this.style = {}; this.className = ''; this.title = ''; this.value = '';
    this.classList = { add() {}, remove() {}, toggle() {}, contains() { return false; } }; }
  appendChild(c) { if (typeof c === 'string') c = document.createTextNode(c); c.parent = this; this.children.push(c); return c; }
  removeChild(c) { this.children = this.children.filter((x) => x !== c); return c; }
  get firstChild() { return this.children[0] || null; }
  get textContent() { return this._text + this.children.map((c) => c.textContent).join(' '); }
  set textContent(v) { this.children = []; this._text = String(v); }
  set innerHTML(v) { this.children = []; this._text = ''; }
  addEventListener(ev, fn) { (this.on = this.on || {})[ev] = fn; } setAttribute() {} removeAttribute() {} querySelectorAll() { return []; }
  querySelector() { return null; } getContext() { return null; }
}
global.Node = Node; // pages check c instanceof Node
const byId = {};
global.document = {
  getElementById(id) { return byId[id] || (byId[id] = new Node('div', id)); },
  createElement(t) { return new Node(t); },
  createTextNode(t) { const n = new Node('#text'); n._text = String(t); return n; },
  createDocumentFragment() { return new Node('#fragment'); },
  addEventListener() {}, body: new Node('body'), documentElement: new Node('html'),
  querySelectorAll() { return []; }, querySelector() { return null; },
};
global.window = global; global.addEventListener = () => {};
global.FormData = class { forEach() {} };
global.requestAnimationFrame = (f) => setTimeout(f, 0);
global.matchMedia = () => ({ matches: false, addEventListener() {} });
let onResult = null;
// The data file is a list of payloads: the first arrives as the tool result,
// each later one is what Refresh fetches.
const payloads = JSON.parse(fs.readFileSync(dataFile, 'utf8'));
let next = 1;
global.jcApp = {
  ready() {}, onToolResult(cb) { onResult = cb; }, onToolCancelled() {}, onToolInput() {},
  parseToolResult(p) { return p; }, callTool(...a) { return (global.__callTool || (() => Promise.resolve(payloads[next++])))(...a); },
  openLink() {}, sendMessage() {}, onThemeChange() {},
};
(async () => {
new Function(page)();
onResult(payloads[0]);
// An optional scenario script drives the page after it loaded: it gets
// click(id), a setter for the fake callTool, and a way to wait.
if (scenarioFile) {
  const h = {
    click: (id) => document.getElementById(id).on.click({ preventDefault() {} }),
    setCallTool: (f) => { global.__callTool = f; },
    wait: (ms) => new Promise((res) => setTimeout(res, ms || 0)),
    byId,
  };
  await new Function('h', 'return (async () => {' + fs.readFileSync(scenarioFile, 'utf8') + '})()')(h);
}
for (let i = 1; i < payloads.length; i++) {
  document.getElementById('refresh-btn').on.click({ preventDefault() {} });
  await new Promise((res) => setTimeout(res, 0));
}
// selfVisible: the element's own display, given the inline style it started
// with (untouched by script), what script set, and the stylesheet.
const selfVisible = (id) => {
  const n = byId[id];
  const d = n ? n.style.display : undefined;
  if (d === undefined) return !cssHidden.has(id) && !inlineHidden.has(id);
  if (d === 'none') return false;
  if (d === '') return !cssHidden.has(id); // clearing the inline style leaves the CSS rule
  return true;
};
const visible = (id) => selfVisible(id) && (ancestors[id] || []).every(selfVisible);
const out = {};
for (const id of new Set([...Object.keys(byId), ...Object.keys(ancestors)])) {
  out[id] = { visible: visible(id), text: byId[id] ? byId[id].textContent.replace(/\s+/g, ' ').trim() : '' };
}
console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`

type renderedSection struct {
	Visible bool   `json:"visible"`
	Text    string `json:"text"`
}

// renderApp runs page's script with data delivered as the tool result and
// returns every element the script touched by id.
func renderApp(t *testing.T, page string, data ...any) map[string]renderedSection {
	t.Helper()
	return renderAppScenario(t, page, "", data...)
}

// renderAppScenario is renderApp with a scenario script (the body of an async
// function taking h; see the harness) run after the first payload rendered.
func renderAppScenario(t *testing.T, page, scenario string, data ...any) map[string]renderedSection {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not on PATH in CI; the MCP App render tests need it")
		}
		t.Skip("node not on PATH; the MCP App pages are rendered where node exists (CI has it)")
	}
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	raw, err := json.Marshal(data) // a list of payloads; see the harness
	if err != nil {
		t.Fatal(err)
	}
	args := []string{write("h.js", appRenderHarness), write("p.html", page), write("d.json", string(raw))}
	if scenario != "" {
		args = append(args, write("s.js", scenario))
	}
	out, err := exec.Command(node, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("render harness failed: %v\n%s", err, out)
	}
	var got map[string]renderedSection
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("harness output: %v\n%s", err, out)
	}
	return got
}

func mustShow(t *testing.T, r map[string]renderedSection, id string, parts ...string) {
	t.Helper()
	if e, ok := r["error"]; ok && e.Visible {
		t.Errorf("page shows an error: %q", e.Text)
	}
	s, ok := r[id]
	if !ok || !s.Visible {
		t.Errorf("#%s is not visible (%+v)", id, s)
		return
	}
	for _, p := range parts {
		if !strings.Contains(s.Text, p) {
			t.Errorf("#%s shows %q, want it to contain %q", id, s.Text, p)
		}
	}
}

// mustShowCount asserts that a section shows sub exactly n times, so one
// section's label cannot stand in for another's.
func mustShowCount(t *testing.T, r map[string]renderedSection, id, sub string, n int) {
	t.Helper()
	mustShow(t, r, id)
	if got := strings.Count(r[id].Text, sub); got != n {
		t.Errorf("#%s shows %q %d times, want %d: %q", id, sub, got, n, r[id].Text)
	}
}

func mustNotShow(t *testing.T, r map[string]renderedSection, id string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(r[id].Text, p) {
			t.Errorf("#%s shows %q, must not contain %q", id, r[id].Text, p)
		}
	}
}

func TestAppsRender_WarningsAreVisible(t *testing.T) {
	cases := map[string]struct {
		page string
		data map[string]any
	}{
		"dashboard":  {dashboardHTML, map[string]any{"users": map[string]any{"total": 1}, "devices": map[string]any{"total": 1}, "warnings": []string{"W-dash"}}},
		"compliance": {complianceHTML, map[string]any{"warnings": []string{"W-comp"}, "mfa": map[string]any{"total": 1, "enrolled": 1, "percentage": 100}}},
		"device":     {deviceHTML, map[string]any{"device": map[string]any{"id": "d1", "hostname": "h"}, "warnings": []string{"W-dev"}}},
		"user":       {userHTML, map[string]any{"user": map[string]any{"id": "u1", "username": "alice"}, "warnings": []string{"W-user"}}},
		"insights":   {insightsHTML, map[string]any{"bins": []any{}, "warnings": []string{"W-ins"}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := renderApp(t, c.page, c.data)
			mustShow(t, r, "warnings", c.data["warnings"].([]string)[0])
		})
	}
}

func TestAppsRender_UnreadableIsNotNone(t *testing.T) {
	t.Run("dashboard all unreadable shows n/a and Unavailable", func(t *testing.T) {
		r := renderApp(t, dashboardHTML, map[string]any{
			"users":   map[string]any{"unreadable": 2, "unavailable": true},
			"devices": map[string]any{"unreadable": 1, "unavailable": true, "os_breakdown": map[string]int{}},
		})
		mustShow(t, r, "stats-grid", "n/a")
		mustShowCount(t, r, "widgets-grid", "Unavailable (see warnings)", 4) // user status, MFA, device OS, connectivity
	})
	t.Run("dashboard partial read says so", func(t *testing.T) {
		r := renderApp(t, dashboardHTML, map[string]any{
			"users":   map[string]any{"total": 1, "active": 1, "mfa_enabled": 1, "mfa_percentage": 100, "unreadable": 1},
			"devices": map[string]any{"total": 1, "unreadable": 1, "os_breakdown": map[string]int{"Mac OS X": 1}},
		})
		mustShow(t, r, "stats-grid", "Users (+1 unreadable)", "Devices (+1 unreadable)")
		mustShow(t, r, "widgets-grid", "MFA adoption is incomplete")
	})
	t.Run("compliance partial read does not claim completeness", func(t *testing.T) {
		r := renderApp(t, complianceHTML, map[string]any{
			"mfa":       map[string]any{"total": 1, "enrolled": 1, "percentage": 100, "unreadable": 1, "without_mfa": []any{}},
			"fde":       map[string]any{"total": 1, "encrypted": 1, "percentage": 100, "unreadable": 2},
			"passwords": map[string]any{"total": 1, "unreadable": 1, "buckets": []any{}},
			"admins":    map[string]any{"total": 2, "unreadable": 1, "list": []any{map[string]any{"email": "a@x.com"}}},
		})
		mustShow(t, r, "mfa-summary", "1 user records could not be read")
		mustShow(t, r, "mfa-without", "No readable active user is missing MFA")
		mustNotShow(t, r, "mfa-without", "All active users have MFA enrolled.")
		mustShow(t, r, "fde-summary", "2 device records could not be read")
		mustShow(t, r, "password-summary", "1 user records could not be read")
		mustShow(t, r, "admin-summary", "1 admin records could not be read")
	})
	t.Run("compliance refresh to an unavailable section drops the old content", func(t *testing.T) {
		good := map[string]any{
			"mfa":       map[string]any{"total": 2, "enrolled": 1, "percentage": 50, "without_mfa": []any{map[string]any{"username": "bob"}}},
			"fde":       map[string]any{"total": 1, "encrypted": 0, "unencrypted": []any{map[string]any{"hostname": "old-host"}}, "by_os": []any{map[string]any{"os": "Mac OS X", "total": 1}}},
			"passwords": map[string]any{"total": 1, "buckets": []any{map[string]any{"label": "<30d", "count": 9}}},
			"admins":    map[string]any{"total": 1, "list": []any{map[string]any{"email": "old@x.com"}}},
		}
		r := renderApp(t, complianceHTML, good, map[string]any{"warnings": []string{"all unreadable"}})
		mustShow(t, r, "mfa-summary", "MFA data not available.")
		mustShow(t, r, "fde-summary", "Device encryption data not available.")
		mustNotShow(t, r, "fde-unencrypted", "old-host")
		mustNotShow(t, r, "fde-by-os", "Mac OS X")
		mustNotShow(t, r, "mfa-without", "bob")
		mustNotShow(t, r, "password-histogram", "9")
		mustNotShow(t, r, "admin-list", "old@x.com")
	})
	t.Run("device all unreadable shows Unavailable, not none", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{
			"device":               map[string]any{"id": "d1", "hostname": "h"},
			"policies_unavailable": true,
			"system_insights":      map[string]any{"logged_in_users_unavailable": true, "disks_unavailable": true},
		})
		mustShow(t, r, "policies", "Unavailable (see warnings)")
		mustNotShow(t, r, "policies", "No policies applied.")
		mustShowCount(t, r, "system-insights", "Unavailable (see warnings)", 2) // sessions, disks
		mustShow(t, r, "system-insights", "Disks Unavailable (see warnings)")
	})
	t.Run("user all ssh keys unreadable shows Unavailable", func(t *testing.T) {
		r := renderApp(t, userHTML, map[string]any{"user": map[string]any{"id": "u1", "username": "alice"}, "ssh_keys_unavailable": true})
		mustShow(t, r, "ssh-keys", "Unavailable (see warnings)")
		mustNotShow(t, r, "ssh-keys", "No SSH keys.")
	})
	t.Run("insights all unreadable shows Unavailable, not no events", func(t *testing.T) {
		r := renderApp(t, insightsHTML, map[string]any{
			"bins": []any{map[string]any{"bucket": "2026-04-24T11:00:00Z", "counts": map[string]int{}}}, "events_unavailable": true,
		})
		mustShow(t, r, "chart", "Unavailable: event records could not be read.")
		mustNotShow(t, r, "chart", "No events in this window.")
		mustShow(t, r, "top-users", "Unavailable: event records could not be read.")
	})
	t.Run("genuinely empty still reads as none", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{"device": map[string]any{"id": "d1", "hostname": "h"}})
		mustShow(t, r, "policies", "No policies applied.")
		r = renderApp(t, insightsHTML, map[string]any{"bins": []any{}})
		mustShow(t, r, "chart", "No events in this window.")
	})
}

// An empty tool result goes through showError; #error is hidden by CSS too.
func TestAppsRender_ErrorIsVisible(t *testing.T) {
	for name, page := range map[string]string{"dashboard": dashboardHTML, "compliance": complianceHTML, "device": deviceHTML, "user": userHTML, "insights": insightsHTML} {
		t.Run(name, func(t *testing.T) {
			r := renderApp(t, page, nil)
			if e := r["error"]; !e.Visible || e.Text == "" {
				t.Errorf("#error must be visible with a message, got %+v", e)
			}
		})
	}
}

func TestAppsRender_ReviewThree(t *testing.T) {
	t.Run("device unreadable uptime shows Unavailable, not missing data", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{
			"device": map[string]any{"id": "d1", "hostname": "h"}, "system_insights": map[string]any{"uptime_unavailable": true},
		})
		mustShow(t, r, "system-insights", "Unavailable (see warnings)")
		mustNotShow(t, r, "system-insights", "No system-insights data")
	})
	t.Run("device policy whose name record was unreadable", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{
			"device":   map[string]any{"id": "d1", "hostname": "h"},
			"policies": []any{map[string]any{"id": "p1", "name_unavailable": true}, map[string]any{"id": "p2"}},
		})
		mustShow(t, r, "policies", "(name unavailable)", "(unnamed)")
	})
	t.Run("dashboard widgets disclose partial reads and bad last-contact times", func(t *testing.T) {
		r := renderApp(t, dashboardHTML, map[string]any{
			"users":   map[string]any{"total": 1, "active": 1, "unreadable": 1},
			"devices": map[string]any{"total": 2, "unreadable": 1, "bad_last_contact": 1, "os_breakdown": map[string]int{"Mac OS X": 2}},
		})
		mustShow(t, r, "widgets-grid",
			"1 user records could not be read; status counts are incomplete.",
			"1 device records could not be read; the OS breakdown is incomplete.",
			"1 device records could not be read; connectivity is incomplete.",
			"1 devices have a last-contact time that could not be parsed")
	})
}

// Review 4: device view, an unparsable last-contact time is "unknown", not a
// confident red "Offline"; a failed policy catalog leaves names unknown.
func TestAppsRender_DeviceConnectivityUnknown(t *testing.T) {
	r := renderApp(t, deviceHTML, map[string]any{
		"device":   map[string]any{"id": "d1", "hostname": "h"},
		"status":   map[string]any{"connectivity": "unknown"},
		"policies": []any{map[string]any{"id": "p1", "name_unavailable": true}},
	})
	found := false
	for _, s := range r {
		if strings.Contains(s.Text, "Connectivity unknown") {
			found = true
		}
	}
	if !found {
		t.Errorf("unknown connectivity must render as such, got %+v", r)
	}
	mustShow(t, r, "policies", "(name unavailable)")
}

// A section whose fetch FAILED says Unavailable (or n/a), never the
// empty-state text; a section fetched fine and empty still says none.
func TestAppsRender_FailedFetchIsNotNone(t *testing.T) {
	dev := map[string]any{"id": "d1", "hostname": "h"}
	t.Run("device policies fetch failed", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{"device": dev, "policies_unavailable": true})
		mustShow(t, r, "policies", "Unavailable")
		mustNotShow(t, r, "policies", "No policies applied.")
	})
	t.Run("device groups fetch failed", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{"device": dev, "groups_unavailable": true})
		mustShow(t, r, "groups", "Unavailable")
		mustNotShow(t, r, "groups", "No group memberships.")
	})
	t.Run("device sessions, disks and uptime fetch failed", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{"device": dev, "system_insights": map[string]any{
			"logged_in_users_unavailable": true, "disks_unavailable": true, "uptime_unavailable": true}})
		mustShow(t, r, "system-insights", "Sessions Unavailable", "Uptime Unavailable", "Disks Unavailable (see warnings)")
		mustShowCount(t, r, "system-insights", "Unavailable (see warnings)", 3)
		mustNotShow(t, r, "system-insights", "—")
	})
	t.Run("device empty but fetched still reads none", func(t *testing.T) {
		r := renderApp(t, deviceHTML, map[string]any{"device": dev})
		mustShow(t, r, "groups", "No group memberships.")
		mustNotShow(t, r, "groups", "Unavailable")
		mustShow(t, r, "policies", "No policies applied.")
		mustNotShow(t, r, "policies", "Unavailable")
		r = renderApp(t, deviceHTML, map[string]any{"device": dev, "system_insights": map[string]any{"uptime_seconds": 90000}})
		mustShow(t, r, "system-insights", "Sessions —")
		mustNotShow(t, r, "system-insights", "Unavailable")
	})
	user := map[string]any{"id": "u1", "username": "alice"}
	t.Run("user ssh keys and groups fetch failed", func(t *testing.T) {
		r := renderApp(t, userHTML, map[string]any{"user": user, "ssh_keys_unavailable": true, "groups_unavailable": true})
		mustShow(t, r, "ssh-keys", "Unavailable")
		mustNotShow(t, r, "ssh-keys", "No SSH keys.")
		mustShow(t, r, "groups", "Unavailable")
		mustNotShow(t, r, "groups", "No group memberships.")
	})
	t.Run("user empty but fetched still reads none", func(t *testing.T) {
		r := renderApp(t, userHTML, map[string]any{"user": user})
		mustShow(t, r, "ssh-keys", "No SSH keys.")
		mustShow(t, r, "groups", "No group memberships.")
		mustNotShow(t, r, "groups", "Unavailable")
	})
	t.Run("dashboard counts and events fetch failed", func(t *testing.T) {
		r := renderApp(t, dashboardHTML, map[string]any{
			"users": map[string]any{"total": 1}, "devices": map[string]any{"total": 1},
			"resources": map[string]any{"user_groups_unavailable": true, "device_groups_unavailable": true,
				"commands_unavailable": true, "policies_unavailable": true, "applications_unavailable": true},
			"events": map[string]any{"unavailable": true},
		})
		mustShow(t, r, "stats-grid", "n/a User Groups", "n/a Device Groups", "n/a Commands", "n/a Policies", "n/a Applications")
		mustNotShow(t, r, "stats-grid", "0 User Groups", "0 Device Groups", "0 Commands", "0 Policies", "0 Applications")
		mustShow(t, r, "widgets-grid", "n/a")
		mustNotShow(t, r, "widgets-grid", "0 directory events")
	})
	t.Run("dashboard zero counts fetched fine still read 0", func(t *testing.T) {
		r := renderApp(t, dashboardHTML, map[string]any{
			"users": map[string]any{"total": 1}, "devices": map[string]any{"total": 1},
			"resources": map[string]any{}, "events": map[string]any{"last_24h": 0},
		})
		mustShow(t, r, "stats-grid", "0 User Groups", "0 Applications")
		mustShow(t, r, "widgets-grid", "0 directory events")
		mustNotShow(t, r, "widgets-grid", "n/a")
	})
}

// External review of #205: a failed recent-events query must not read as
// "No recent activity" (in an access review: a dormant account).
func TestAppsRender_RecentEventsUnavailable(t *testing.T) {
	for name, c := range map[string]struct {
		page string
		data map[string]any
	}{
		"user":   {userHTML, map[string]any{"user": map[string]any{"id": "u1", "username": "alice"}, "recent_events_unavailable": true}},
		"device": {deviceHTML, map[string]any{"device": map[string]any{"id": "d1", "hostname": "h"}, "recent_events_unavailable": true}},
	} {
		t.Run(name, func(t *testing.T) {
			r := renderApp(t, c.page, c.data)
			mustShow(t, r, "recent-events", "Unavailable (see warnings)")
			mustNotShow(t, r, "recent-events", "No recent activity")
		})
	}
	r := renderApp(t, userHTML, map[string]any{"user": map[string]any{"id": "u1", "username": "alice"}})
	mustShow(t, r, "recent-events", "No recent activity in last 30 days.")
}

func TestRenderDeviceMDMBadge(t *testing.T) {
	dev := map[string]any{"id": "d1", "hostname": "h"}
	r := renderApp(t, deviceHTML, map[string]any{"device": dev, "status": map[string]any{"mdm_unknown": true}})
	mustShow(t, r, "badges", "MDM status unknown")
	r = renderApp(t, deviceHTML, map[string]any{"device": dev, "status": map[string]any{"mdm_enrolled": true}})
	mustShow(t, r, "badges", "MDM enrolled")
	mustNotShow(t, r, "badges", "MDM status unknown")
}

// JCCLI-13 live shapes: a physical-disk row (no free space) shows name, type
// and size, with no Free/Usage columns and no "0 B"; a row with a free figure
// still gets them.
func TestAppsRender_DeviceDisksLiveShape(t *testing.T) {
	dev := map[string]any{"id": "d1", "hostname": "h"}
	r := renderApp(t, deviceHTML, map[string]any{"device": dev, "system_insights": map[string]any{
		"disks": []any{map[string]any{"name": `\\.\PHYSICALDRIVE0`, "type": "SCSI", "size_bytes": 500107862016}}}})
	mustShow(t, r, "system-insights", "Disk", "PHYSICALDRIVE0", "SCSI")
	mustNotShow(t, r, "system-insights", "Free", "Usage", "0 B")

	r = renderApp(t, deviceHTML, map[string]any{"device": dev, "system_insights": map[string]any{
		"disks": []any{map[string]any{"name": "/", "size_bytes": 100, "free_bytes": 0}}}})
	mustShow(t, r, "system-insights", "Free", "Usage")
}

// JCCLI-13 live shapes: MDM enrolled, not enrolled and unknown each read as such.
func TestAppsRender_DeviceMDMStates(t *testing.T) {
	dev := map[string]any{"id": "d1", "hostname": "h"}
	r := renderApp(t, deviceHTML, map[string]any{"device": dev, "status": map[string]any{"mdm_enrolled": true}})
	if !anyShows(r, "MDM enrolled") {
		t.Error("enrolled device must show the MDM enrolled badge")
	}
	r = renderApp(t, deviceHTML, map[string]any{"device": dev, "status": map[string]any{"mdm_unknown": true}})
	if !anyShows(r, "MDM status unknown") || anyShows(r, "MDM enrolled") {
		t.Error("undecidable MDM must say unknown, not enrolled")
	}
	r = renderApp(t, deviceHTML, map[string]any{"device": dev, "status": map[string]any{}})
	if anyShows(r, "MDM enrolled") || anyShows(r, "MDM status unknown") {
		t.Error("a not-enrolled device shows neither badge")
	}
}

// anyShows reports whether any visible section's text contains sub.
func anyShows(r map[string]renderedSection, sub string) bool {
	for _, s := range r {
		if s.Visible && strings.Contains(s.Text, sub) {
			return true
		}
	}
	return false
}

// --- Recipe Runner ---

// recipeRunScenario selects a recipe, then runs it with callTool answering
// with the given JS expression (a result object).
func recipeRunScenario(resultJS string) string {
	return `
if (!h.byId["recipe-grid"].children.length) throw new Error("recipe list not rendered");
const item = h.byId["recipe-grid"].children[0];
item.on.click();
h.setCallTool(async () => (` + resultJS + `));
h.click("action-execute");
await h.wait(5);
`
}

var recipeListFixture = map[string]any{
	"recipes": []map[string]any{{
		"name": "four", "step_count": 4, "source": "user",
		"step_names": []string{"s1", "s2", "s3", "s4"},
	}},
}

// The harness's parseToolResult is the identity, so scenarios hand the page
// the already-parsed payload.
func execScenario(exec map[string]any) string {
	b, _ := json.Marshal(map[string]any{"execution": exec})
	return recipeRunScenario(string(b))
}

func TestRecipeRunnerRender_Partial(t *testing.T) {
	r := renderAppScenario(t, recipeRunnerHTML, execScenario(map[string]any{
		"status": "partial", "message": "Recipe completed with 1 failed step(s): s1",
		"steps": []map[string]any{
			{"name": "s1", "status": "failed", "error": "boom"},
			{"name": "s2", "status": "success"},
			{"name": "s3", "status": "success"},
			{"name": "s4", "status": "skipped"},
		},
	}), recipeListFixture)
	mustShow(t, r, "outcome", "Completed with failures", "failed step(s): s1")
	mustNotShow(t, r, "outcome", "Succeeded", "Failed steps:")
	// Without a server message the page names the failed steps itself.
	r = renderAppScenario(t, recipeRunnerHTML, execScenario(map[string]any{
		"status": "partial",
		"steps": []map[string]any{
			{"name": "s1", "status": "failed"}, {"name": "s2", "status": "success"},
			{"name": "s3", "status": "success"}, {"name": "s4", "status": "success"},
		},
	}), recipeListFixture)
	mustShow(t, r, "outcome", "Completed with failures", "Failed steps: s1")
}

func TestRecipeRunnerRender_MissingAndUnknownStatus(t *testing.T) {
	r := renderAppScenario(t, recipeRunnerHTML, execScenario(map[string]any{
		"steps": []map[string]any{
			{"name": "s1"},
			{"name": "s2", "status": "weird"},
			{"name": "s3", "status": "success"},
			{"name": "s4", "status": "success"},
		},
	}), recipeListFixture)
	mustShow(t, r, "outcome", "Outcome unknown")
	mustNotShow(t, r, "outcome", "Succeeded", "Failed")
	mustShowCount(t, r, "step-list", "unknown", 2)
	r = renderAppScenario(t, recipeRunnerHTML, execScenario(map[string]any{"status": "bogus", "steps": []map[string]any{}}), recipeListFixture)
	mustShow(t, r, "outcome", "Outcome unknown")
	mustNotShow(t, r, "outcome", "Succeeded")
}

func TestRecipeRunnerRender_StoppedStepsAreNotRun(t *testing.T) {
	r := renderAppScenario(t, recipeRunnerHTML, execScenario(map[string]any{
		"status": "failed", "message": "Failed at s2",
		"steps": []map[string]any{
			{"name": "s1", "status": "success"},
			{"name": "s2", "status": "failed", "error": "x"},
		},
	}), recipeListFixture)
	mustShow(t, r, "outcome", "Failed")
	mustShowCount(t, r, "step-list", "not run", 2)
	mustShow(t, r, "step-list", "s3", "s4")
}

func TestRecipeRunnerRender_SuccessStaysSucceeded(t *testing.T) {
	r := renderAppScenario(t, recipeRunnerHTML, execScenario(map[string]any{
		"status": "success", "message": "done",
		"steps": []map[string]any{
			{"name": "s1", "status": "success"}, {"name": "s2", "status": "success"},
			{"name": "s3", "status": "skipped"}, {"name": "s4", "status": "success"},
		},
	}), recipeListFixture)
	mustShow(t, r, "outcome", "Succeeded", "done")
	mustNotShow(t, r, "step-list", "not run")
}

func TestRecipeRunnerRender_ListWarnings(t *testing.T) {
	r := renderApp(t, recipeRunnerHTML, map[string]any{
		"recipes":  []map[string]any{},
		"warnings": []string{"Skipped recipe file broken.yaml: bad yaml"},
	})
	mustShow(t, r, "warnings", "broken.yaml")
}

// A callTool that gives up waiting (timedOut) and answers later: the page
// says the outcome is unknown, never "Run failed", then shows the result.
func TestRecipeRunnerRender_TimeoutThenLateResult(t *testing.T) {
	scenario := `
h.byId["recipe-grid"].children[0].on.click();
let late;
h.setCallTool((name, args, opts) => {
  if (!opts || !(opts.timeoutMs > 30000)) throw new Error("execute must not use the 30s wait");
  late = opts.onLate;
  return Promise.reject(Object.assign(new Error("tools/call timed out"), { timedOut: true }));
});
h.click("action-execute");
await h.wait(5);
late({ execution: { status: "success", message: "done", steps: [
  {name:"s1",status:"success"},{name:"s2",status:"success"},{name:"s3",status:"success"},{name:"s4",status:"success"}] } }, null);
await h.wait(5);
`
	r := renderAppScenario(t, recipeRunnerHTML, scenario, recipeListFixture)
	mustShow(t, r, "outcome", "Succeeded")
	mustNotShow(t, r, "error", "Run failed")
}

func TestRecipeRunnerRender_TimeoutShowsOutcomeUnknown(t *testing.T) {
	scenario := `
h.byId["recipe-grid"].children[0].on.click();
h.setCallTool(() => Promise.reject(Object.assign(new Error("tools/call timed out"), { timedOut: true })));
h.click("action-execute");
await h.wait(5);
`
	r := renderAppScenario(t, recipeRunnerHTML, scenario, recipeListFixture)
	if e := r["error"]; !e.Visible || !strings.Contains(e.Text, "Outcome unknown") || !strings.Contains(e.Text, "Check before running it again") || !strings.Contains(e.Text, "reload") {
		t.Errorf("error = %+v", e)
	}
	mustNotShow(t, r, "error", "Run failed")
}

// After a timeout, Run stays locked (a second run could write twice) but the
// read-only Plan preview does not.
func TestRecipeRunnerRender_TimeoutKeepsPlanUsable(t *testing.T) {
	scenario := `
h.byId["recipe-grid"].children[0].on.click();
h.setCallTool(() => Promise.reject(Object.assign(new Error("tools/call timed out"), { timedOut: true })));
h.click("action-execute");
await h.wait(5);
if (!h.byId["action-execute"].disabled) throw new Error("Run was unlocked after a timeout");
if (h.byId["action-plan"].disabled) throw new Error("Plan stayed locked after a timeout");
`
	renderAppScenario(t, recipeRunnerHTML, scenario, recipeListFixture)
}

func TestComplianceRender_AdminListCapped(t *testing.T) {
	rows := []map[string]any{{"email": "a@x"}}
	r := renderApp(t, complianceHTML, map[string]any{
		"admins": map[string]any{"total": 250, "list": rows, "unreadable": 199},
	})
	mustShow(t, r, "admin-summary", "Showing the first 200 of 250 admins")
	r = renderApp(t, complianceHTML, map[string]any{
		"admins": map[string]any{"total": 1, "list": rows},
	})
	mustNotShow(t, r, "admin-summary", "Showing the first")
}

// A late result for recipe A that lands after the user went back and picked
// recipe B must come back into view, under A's title and with A's step names.
func TestRecipeRunnerRender_LateResultAfterNavigatingAway(t *testing.T) {
	scenario := `
h.byId["recipe-grid"].children[0].on.click();
let late;
h.setCallTool((name, args, opts) => {
  late = opts.onLate;
  return Promise.reject(Object.assign(new Error("tools/call timed out"), { timedOut: true }));
});
h.click("action-execute");
await h.wait(5);
h.click("back-btn");
h.byId["recipe-grid"].children[1].on.click();
await h.wait(5);
late({ execution: { status: "failed", message: "stopped", steps: [
  {name:"a1",status:"success"},{name:"a2",status:"failed",error:"x"}] } }, null);
await h.wait(5);
`
	twoRecipes := map[string]any{"recipes": []map[string]any{
		{"name": "alpha", "step_count": 4, "source": "user", "step_names": []string{"a1", "a2", "a3", "a4"}},
		{"name": "beta", "step_count": 6, "source": "user", "step_names": []string{"b1", "b2", "b3", "b4", "b5", "b6"}},
	}}
	r := renderAppScenario(t, recipeRunnerHTML, scenario, twoRecipes)
	mustShow(t, r, "outcome", "Failed")
	mustShow(t, r, "result-title", "alpha")
	mustShowCount(t, r, "step-list", "not run", 2)
	mustShow(t, r, "step-list", "a3", "a4")
	mustNotShow(t, r, "step-list", "b3")
}

// The host or transport giving up (no timedOut flag) is not the server's
// verdict: the run may still be going, so the page must not say "Run failed".
func TestRecipeRunnerRender_HostErrorIsOutcomeUnknown(t *testing.T) {
	scenario := `
h.byId["recipe-grid"].children[0].on.click();
h.setCallTool(() => Promise.reject(new Error("Request timed out")));
h.click("action-execute");
await h.wait(5);
`
	r := renderAppScenario(t, recipeRunnerHTML, scenario, recipeListFixture)
	if e := r["error"]; !e.Visible || !strings.Contains(e.Text, "Outcome unknown") || !strings.Contains(e.Text, "Request timed out") {
		t.Errorf("error = %+v", e)
	}
	mustNotShow(t, r, "error", "Run failed")
}

// JCCLI-15 AC9: in a read-only server recipe_run is not listed, so the runner
// says runs are disabled, keeps Plan and Run locked, and never calls the tool,
// even while the user is on a recipe's form.
func TestRecipeRunnerRender_ReadOnlyDisablesRuns(t *testing.T) {
	scenario := `
h.byId["recipe-grid"].children[0].on.click();
let called = false;
h.setCallTool(() => { called = true; return Promise.reject(new Error("unexpected call")); });
if (!h.byId["action-plan"].disabled) throw new Error("Plan is enabled in read-only mode");
if (!h.byId["action-execute"].disabled) throw new Error("Run is enabled in read-only mode");
h.click("action-plan");
h.click("action-execute");
await h.wait(5);
if (called) throw new Error("the page called recipe_run in read-only mode");
`
	ro := map[string]any{"recipes": recipeListFixture["recipes"], "read_only": true}
	r := renderAppScenario(t, recipeRunnerHTML, scenario, ro)
	mustShow(t, r, "warnings", "Recipe runs are disabled", "read-only mode")
	if e := r["error"]; e.Visible {
		t.Errorf("page shows an error: %q", e.Text)
	}
}
