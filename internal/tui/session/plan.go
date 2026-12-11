package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/TheJumpCloud/jc-cli/internal/tui/safetext"
)

// Plan holds a snapshot of a reviewed action. Invalidate it when its screen,
// session, selection or payload changes. It cannot be executed twice.
type Plan struct {
	mu        sync.Mutex
	session   *Session
	action    Action
	valid     bool
	before    []byte
	sensitive []string
	name      string
	also      []string
}

// NewPlan snapshots an action and its prior JSON state. name is the exact
// target name (or stable ID if unnamed) for a single user/device delete.
// Sensitive paths use the same syntax as NewAction.
func NewPlan(s *Session, a Action, before []byte, name string, sensitive ...string) *Plan {
	a.Argv = append([]string(nil), a.Argv...)
	a.Targets = append([]string(nil), a.Targets...)
	a.Plan = append([]byte(nil), a.Plan...)
	sensitive = append(append([]string(nil), a.sensitive...), sensitive...)
	return &Plan{session: s, action: a, valid: true, before: append([]byte(nil), before...), sensitive: sensitive, name: name}
}

// AlsoShow adds display-only lines to Details.Targets (the second object of an
// action, such as the device a command runs on). They are not part of the
// authorized action, its hash or its confirmation phrase.
func (p *Plan) AlsoShow(labels ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.also = append(p.also, labels...)
}

// Invalidate permanently closes the plan, including any pending confirmation.
func (p *Plan) Invalidate() { p.mu.Lock(); defer p.mu.Unlock(); p.valid = false }

// Details is display-only; it never grants execution authority.
type Details struct {
	Verb, Class, Org, Command string
	Targets                   []string
	Count                     int // authorized targets only; display-only extras are excluded
	Diff                      []string
	Phrase                    string
}

// Details returns a sanitized view; it does not expose the execution payload.
func (p *Plan) Details() Details {
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.action
	d := Details{Org: "unknown", Class: "unknown", Targets: SanitizeArgv(a.Targets)}
	if p.session != nil {
		if p.session.OrgID() != "" {
			d.Org = SanitizeArgv([]string{p.session.OrgID()})[0]
		}
		if p.session.options.Lookup != nil {
			if c, ok := p.session.options.Lookup(strings.Join(a.Argv, " ")); ok {
				d.Class = c
			}
		}
	}
	if len(a.Argv) > 0 {
		d.Verb = SanitizeArgv(a.Argv)[len(a.Argv)-1]
	}
	preview := NewAction(a.Argv, a.Targets, a.Plan, p.sensitive...)
	d.Command = strings.SplitN(strings.TrimPrefix(preview.Preview, "Command: "), "\n", 2)[0]
	d.Count = len(d.Targets)
	d.Targets = append(d.Targets, p.also...)
	d.Diff = planDiff(p.before, a.Plan, p.sensitive)
	path := strings.Join(a.Argv, " ")
	n := len(a.Targets)
	switch {
	case path == "jc users delete" || path == "jc devices delete" || path == "jc bulk users" || path == "jc bulk devices":
		if n == 1 && !strings.HasPrefix(path, "jc bulk ") {
			d.Phrase = cleanPhrase(p.name, a.Targets[0])
		} else if n > 0 {
			noun := "users"
			if path == "jc devices delete" || path == "jc bulk devices" {
				noun = "devices"
			}
			d.Phrase = fmt.Sprintf("delete %d %s", n, noun)
		}
	case d.Class == "destructive" && n == 1:
		// Every other destructive class types the exact target name (or ID).
		d.Phrase = cleanPhrase(p.name, a.Targets[0])
	case d.Class == "destructive" && n > 1:
		d.Phrase = fmt.Sprintf("%s %d targets", d.Verb, n)
	}
	return d
}

// cleanPhrase is the text the operator types: the name sanitized exactly as the
// confirm view sanitizes it (safetext) with whitespace collapsed, so what is
// shown is exactly what can be typed. An empty result falls back to the ID,
// never to "no phrase".
func cleanPhrase(name, id string) string {
	clean := func(s string) string { return strings.Join(strings.Fields(safetext.Text(s)), " ") }
	if p := clean(name); p != "" {
		return p
	}
	if p := clean(id); p != "" {
		return p
	}
	return "confirm"
}

// Execute consumes authorization immediately before calling run, at most once.
// The passed session must be the same session that created the plan.
func (p *Plan) Execute(s *Session, run func(Action)) error {
	p.mu.Lock()
	if !p.valid {
		p.mu.Unlock()
		return errors.New("plan invalidated")
	}
	p.valid = false
	a := p.action
	if s == nil || s != p.session || run == nil {
		p.mu.Unlock()
		return errors.New("plan session mismatch")
	}
	token, err := s.Authorize(a)
	if err == nil {
		err = token.Consume(s, a)
	}
	p.mu.Unlock()
	if err != nil {
		return err
	}
	run(a)
	return nil
}

func planDiff(before, after []byte, sensitive []string) []string {
	// Reuse the preview redaction for both sides, including opaque input.
	fields := func(b []byte) string {
		a := NewAction(nil, nil, b, sensitive...)
		s := strings.SplitN(a.Preview, "Fields: ", 2)
		if len(s) < 2 {
			return "[hidden]"
		}
		return strings.SplitN(s[1], "\nSHA-256:", 2)[0]
	}
	var old, next any
	if json.Unmarshal([]byte(fields(before)), &old) != nil {
		old = nil
	}
	if json.Unmarshal([]byte(fields(after)), &next) != nil {
		return []string{"[opaque plan hidden]"}
	}
	var out []string
	var walk func(string, any, any)
	walk = func(path string, x, y any) {
		xm, xok := x.(map[string]any)
		ym, yok := y.(map[string]any)
		if xok || yok {
			keys := map[string]bool{}
			for k := range xm {
				keys[k] = true
			}
			for k := range ym {
				keys[k] = true
			}
			var sorted []string
			for k := range keys {
				sorted = append(sorted, k)
			}
			sort.Strings(sorted)
			for _, k := range sorted {
				n := k
				if path != "" {
					n = path + "." + k
				}
				walk(n, xm[k], ym[k])
			}
			return
		}
		xa, xok := x.([]any)
		ya, yok := y.([]any)
		if xok || yok {
			n := len(xa)
			if len(ya) > n {
				n = len(ya)
			}
			for i := 0; i < n; i++ {
				var a, b any
				if i < len(xa) {
					a = xa[i]
				}
				if i < len(ya) {
					b = ya[i]
				}
				walk(fmt.Sprintf("%s[%d]", path, i), a, b)
			}
			return
		}
		if x == "[redacted]" || y == "[redacted]" || x == "[hidden]" || y == "[hidden]" {
			out = append(out, path+": changed (hidden)")
			return
		}
		xb, _ := json.Marshal(x)
		yb, _ := json.Marshal(y)
		if string(xb) == string(yb) {
			return
		}
		out = append(out, fmt.Sprintf("%s: %s -> %s", path, xb, yb))
	}
	walk("", old, next)
	return out
}
