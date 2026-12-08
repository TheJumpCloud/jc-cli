package mcp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// callTool waits 30 s by default. A caller can pass its own wait and an
// onLate hook: on timeout the call rejects with timedOut, but a response that
// still arrives is handed to onLate instead of being dropped.
const callTimeoutHarness = `
const src = require('fs').readFileSync(process.argv[2], 'utf8');
const posted = [], listeners = [];
const parent = { postMessage: (m) => posted.push(JSON.parse(JSON.stringify(m))) };
global.window = { parent, innerWidth: 800, addEventListener: (_t, f) => listeners.push(f) };
global.document = { documentElement: { style: {}, getBoundingClientRect: () => ({ height: 1 }) }, body: {} };
global.ResizeObserver = class { observe() {} };
global.requestAnimationFrame = (f) => f();
new Function(src)();
const fromHost = (data) => listeners.forEach((f) => f({ data, source: parent }));
const flush = () => new Promise((r) => setTimeout(r, 30));
const jc = window.jcApp;
(async () => {
  const out = {};
  jc.ready('T', '1');
  await flush();
  fromHost({ jsonrpc: '2.0', id: posted[0].id, result: { hostContext: {} } });
  await flush();
  let late = null;
  const p = jc.callTool('recipe_run', {}, { timeoutMs: 10, onLate: (r, e) => { late = { r, e }; } });
  p.catch(() => {});
  await flush();
  const call = posted.find((m) => m.method === 'tools/call');
  try { await p; out.settled = 'resolved'; } catch (e) { out.settled = 'rejected'; out.timedOut = !!e.timedOut; out.msg1 = e.message; }
  fromHost({ jsonrpc: '2.0', id: call.id, result: { ok: 1 } });
  out.late = late && late.r;
  // without onLate the pending entry is dropped on timeout
  const p2 = jc.callTool('x', {}, { timeoutMs: 10 });
  p2.catch(() => {});
  await flush();
  const call2 = posted.filter((m) => m.method === 'tools/call')[1];
  try { await p2; } catch (e) { out.plainTimedOut = !!e.timedOut; out.msg = e.message; }
  console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`

func TestCommonJSCallToolTimeoutOption(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not on PATH in CI")
		}
		t.Skip("node not on PATH")
	}
	dir := t.TempDir()
	js, harness := filepath.Join(dir, "common.js"), filepath.Join(dir, "harness.js")
	if err := os.WriteFile(js, []byte(appCommonJS), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(harness, []byte(callTimeoutHarness), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command(node, harness, js).CombinedOutput()
	if err != nil {
		t.Fatalf("harness failed: %v\n%s", err, raw)
	}
	var got struct {
		Settled       string         `json:"settled"`
		TimedOut      bool           `json:"timedOut"`
		Late          map[string]any `json:"late"`
		PlainTimedOut bool           `json:"plainTimedOut"`
		Msg           string         `json:"msg"`
		Msg1          string         `json:"msg1"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if got.Settled != "rejected" || !got.TimedOut {
		t.Errorf("timed-out call: settled=%s timedOut=%v", got.Settled, got.TimedOut)
	}
	if got.Late["ok"] != float64(1) {
		t.Errorf("late response was not delivered to onLate: %v", got.Late)
	}
	// The per-call timeout must be the one used: ignoring it falls back to
	// 30 s, which still times out here, only later.
	if !strings.Contains(got.Msg1, "0.01s") || !strings.Contains(got.Msg, "0.01s") {
		t.Errorf("timeoutMs was not applied: %q / %q", got.Msg1, got.Msg)
	}
	if got.PlainTimedOut {
		t.Errorf("a call without onLate must keep the old timeout behaviour")
	}
}
