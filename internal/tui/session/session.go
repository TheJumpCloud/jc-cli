// Package session defines the TUI's session and authorization boundary.
package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
)

// Destination carries navigation intent without depending on a screen.
//
// Query (list destinations only; it is empty when ID is set) is the one
// encoding every producer and consumer shares, the filter prompt's chip text:
// one chip per line, either "~term" (a search, at most one) or "field:op:value"
// with op one of eq ne gt gte lt lte. The value is everything after the second
// colon, so it may hold = < > ! : ~ freely. Inside a chip a backslash, LF and CR
// are written \\, \n and \r, and a chip is trimmed of edge whitespace. A control
// character in the decoded chip is an error. The filter prompt's looser forms
// ("os=macOS", "os:macOS", a bare word) are accepted when reading. Sort is
// "field" or "-field". Build and read Query only with screen.EncodeDestinationQuery
// and screen.ParseDestinationQuery; never concatenate it by hand.
type Destination struct {
	Resource, ID, Query, Sort string
	InsightsScope             string
}

// LookupClass resolves a canonical command path against the CLI manifest.
type LookupClass func(string) (string, bool)

type Options struct {
	Profile, OrgID, Role string
	Hosts                api.ResolvedHosts
	Fetcher              *fetch.Fetcher
	Lookup               LookupClass
	Epoch                uint64
}

// Session is a snapshot; callers cannot change its identity or policy.
type Session struct {
	options Options
	mu      sync.RWMutex
	actions any // supported-action provider, see WithActions
}

func New(o Options) *Session {
	o.Hosts.Overridden = append([]string(nil), o.Hosts.Overridden...)
	return &Session{options: o}
}
func (s *Session) Profile() string { return s.options.Profile }
func (s *Session) OrgID() string   { return s.options.OrgID }
func (s *Session) Role() string    { return s.options.Role }
func (s *Session) Epoch() uint64   { return s.options.Epoch }
func (s *Session) Hosts() api.ResolvedHosts {
	h := s.options.Hosts
	h.Overridden = append([]string(nil), h.Overridden...)
	return h
}
func (s *Session) Fetcher() *fetch.Fetcher { return s.options.Fetcher }

// Consumer is implemented by screens that need session services before Init.
type Consumer interface{ SetSession(*Session) }

// Action describes a reviewed operation. Plan is the exact execution payload,
// not the redacted preview. Argv contains canonical command path components only.
type Action struct {
	Argv      []string
	Targets   []string
	Plan      []byte
	Preview   string
	sensitive []string
}

// NewAction snapshots the execution payload and derives its redacted preview.
// Sensitive paths use dot-separated JSON keys and * for any array index.
func NewAction(argv, targets []string, plan []byte, sensitive ...string) Action {
	a := Action{Argv: append([]string(nil), argv...), Targets: append([]string(nil), targets...), Plan: append([]byte(nil), plan...), sensitive: append([]string(nil), sensitive...)}
	sum := sha256.Sum256(plan)
	fields := "[opaque plan hidden]"
	if b, err := json.MarshalIndent(RedactPlan(plan, sensitive...), "", "  "); err == nil {
		fields = string(b)
	}
	a.Preview = fmt.Sprintf("Command: %s\nTargets: %s\nFields: %s\nSHA-256: %x", strings.Join(SanitizeArgv(argv), " "), strings.Join(SanitizeArgv(targets), ", "), fields, sum)
	return a
}

// RedactPlan returns a display-only JSON value. Invalid or scalar plans are hidden.
// Paths are case-insensitive, dot-separated, and may use * for array indices.
func RedactPlan(plan []byte, sensitive ...string) any {
	var value any
	if json.Unmarshal(plan, &value) != nil {
		return "[opaque plan hidden]"
	}
	switch value.(type) {
	case map[string]any, []any:
		return redact(value, nil, sensitive)
	default:
		return "[opaque plan hidden]"
	}
}

func sensitivePath(path []string, sensitive []string) bool {
	for _, candidate := range sensitive {
		parts := strings.Split(candidate, ".")
		if len(parts) != len(path) {
			continue
		}
		match := true
		for i := range parts {
			if parts[i] != "*" && !strings.EqualFold(parts[i], path[i]) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func redact(value any, path, sensitive []string) any {
	if sensitivePath(path, sensitive) {
		return "[redacted]"
	}
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		sensitiveValue := false
		for _, field := range []string{"name", "key", "uri", "configFieldID"} {
			if label, ok := v[field].(string); ok && (secretKey(label) || field == "configFieldID") {
				sensitiveValue = true
			}
		}
		_, rowHasValue := v["value"]
		for k, item := range v {
			child := append(append([]string(nil), path...), k)
			if (secretKey(k) && !(rowHasValue && strings.EqualFold(k, "key"))) || strings.EqualFold(k, "command") || strings.EqualFold(k, "payload") || (strings.EqualFold(k, "value") && sensitiveValue) {
				out[k] = "[redacted]"
			} else {
				out[k] = redact(item, child, sensitive)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			// A scalar loses its key context only when the array itself is unnamed
			// (the plan root); under a named key it is hidden only if its path is
			// declared sensitive. Secret-named keys are redacted before we get here.
			child := append(append([]string(nil), path...), strconv.Itoa(i))
			switch item.(type) {
			case map[string]any, []any:
				out[i] = redact(item, child, sensitive)
			default:
				out[i] = redactScalarItem(v, i, path, child, sensitive)
			}
		}
		return out
	case string:
		if strings.Contains(v, "<") || strings.Contains(v, "-----BEGIN ") {
			return "[embedded content hidden]"
		}
		var nested any
		if json.Unmarshal([]byte(v), &nested) == nil {
			switch nested.(type) {
			case map[string]any, []any:
				return redact(nested, path, sensitive)
			}
		}
		return sanitizeURL(v)
	}
	return value
}

// redactScalarItem redacts v[i], a scalar array element. Elements of an unnamed
// array are hidden. In a named one, an element that follows a secret-named
// element (an argv-style ["--password", "x"] pair) or is a secret-named k=v
// is hidden; anything else is redacted like any other value.
func redactScalarItem(v []any, i int, path, child, sensitive []string) any {
	if len(path) == 0 {
		return "[hidden]"
	}
	if i > 0 {
		if prev, ok := v[i-1].(string); ok && secretKey(strings.TrimLeft(prev, "-")) {
			return "[hidden]"
		}
	}
	if s, ok := v[i].(string); ok {
		if k, _, has := strings.Cut(s, "="); has && secretKey(strings.TrimLeft(k, "-")) {
			return k + "=[redacted]"
		}
	}
	return redact(v[i], child, sensitive)
}

func secretKey(key string) bool {
	lower := strings.ToLower(key)
	for _, word := range []string{"password", "passphrase", "passcode", "passwd", "secret", "token", "apikey", "api_key", "key", "credential", "private", "certificate", "psk", "pwd", "pin", "otp", "auth", "salt", "hash", "recovery", "wpa", "webhook", "bearer"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return lower == "pw" || lower == "p"
}

func sanitizeURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		if strings.Contains(s, "://") {
			return "[URL hidden]"
		}
		return s
	}
	if u.Scheme == "" || u.Host == "" {
		return s
	}
	if u.User != nil {
		u.User = url.User("redacted")
	}
	q := u.Query()
	for k := range q {
		if secretKey(k) {
			q.Set(k, "[redacted]")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// SanitizeArgv returns a display-only copy; never use it for execution.
func SanitizeArgv(argv []string) []string {
	out := make([]string, len(argv))
	hideNext := false
	for i, arg := range argv {
		if hideNext {
			out[i] = "[redacted]"
			hideNext = false
			continue
		}
		if strings.ContainsAny(arg, " \t\r\n") {
			out[i] = "[argument hidden]"
			continue
		}
		if strings.Contains(arg, "://") && !strings.HasPrefix(arg, "-") {
			out[i] = sanitizeURL(arg)
			continue
		}
		key, _, hasValue := strings.Cut(arg, "=")
		if secretKey(strings.TrimLeft(key, "-")) {
			if hasValue {
				out[i] = key + "=[redacted]"
			} else if strings.HasPrefix(arg, "-") {
				out[i] = arg
				hideNext = true
			} else {
				// A bare word that merely names a secret ("reset-password") is a
				// command word, not a value; values arrive via =, or after a flag.
				out[i] = sanitizeURL(arg)
			}
		} else if hasValue {
			out[i] = key + "=" + sanitizeURL(strings.TrimPrefix(arg, key+"="))
		} else {
			out[i] = sanitizeURL(arg)
		}
	}
	return out
}

// Check denies unknown actions and refuses tenant writes without a classified session.
func (s *Session) Check(a Action) error {
	path := strings.Join(a.Argv, " ")
	if path == "local bookmarks" {
		return nil
	}
	if s == nil || s.options.Lookup == nil {
		return errors.New("missing session or command classification")
	}
	// An environment key alone does not prove which profile's policy applies.
	// Fail closed until the session carries a verified credential identity.
	if s.options.Profile == "" {
		return errors.New("writes blocked: no profile is attached to this session")
	}
	class, ok := s.options.Lookup(path)
	if !ok {
		return errors.New("missing command classification")
	}
	switch class {
	case "read-only":
		return nil
	case "mutating", "destructive":
		if s.options.Role != "" {
			return fmt.Errorf("profile %q does not permit tenant writes", s.options.Profile)
		}
		if len(a.Plan) == 0 || len(a.Targets) == 0 {
			return errors.New("write requires a plan and stable targets")
		}
		for _, id := range a.Targets {
			if strings.TrimSpace(id) == "" {
				return errors.New("empty target")
			}
		}
		return nil
	default:
		return errors.New("invalid tenant action classification")
	}
}

// Authorization is single-use and bound to one session and exact action.
type Authorization struct {
	mu      sync.Mutex
	session *Session
	digest  [32]byte
	used    bool
}

func digest(a Action) [32]byte { b, _ := json.Marshal(a); return sha256.Sum256(b) }

// Authorize is called only after the user confirms the displayed plan.
func (s *Session) Authorize(a Action) (*Authorization, error) {
	if err := s.Check(a); err != nil {
		return nil, err
	}
	return &Authorization{session: s, digest: digest(a)}, nil
}

// Consume rechecks policy immediately before execution and burns the token even on mismatch.
func (t *Authorization) Consume(s *Session, a Action) error {
	if t == nil {
		return errors.New("missing authorization")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.used {
		return errors.New("authorization already used")
	}
	t.used = true
	if s == nil || t.session != s || t.digest != digest(a) {
		return errors.New("authorization does not match session or plan")
	}
	return s.Check(a)
}
