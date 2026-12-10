// Package session defines the TUI's session and authorization boundary.
package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
)

// Destination carries navigation intent without depending on a screen.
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
type Session struct{ options Options }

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
	Argv    []string
	Targets []string
	Plan    []byte
	Preview string
}

// NewAction snapshots the execution payload and derives its redacted preview.
func NewAction(argv, targets []string, plan []byte) Action {
	a := Action{Argv: append([]string(nil), argv...), Targets: append([]string(nil), targets...), Plan: append([]byte(nil), plan...)}
	sum := sha256.Sum256(plan)
	fields := "[opaque plan hidden]"
	var value any
	if json.Unmarshal(plan, &value) == nil {
		if _, ok := value.(map[string]any); ok {
			if b, err := json.MarshalIndent(redact(value), "", "  "); err == nil {
				fields = string(b)
			}
		}
	}
	a.Preview = fmt.Sprintf("Command: %s\nTargets: %s\nFields: %s\nSHA-256: %x", strings.Join(argv, " "), strings.Join(targets, ", "), fields, sum)
	return a
}

func redact(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		sensitiveValue := false
		for _, field := range []string{"name", "key", "configFieldID"} {
			if label, ok := v[field].(string); ok && secretKey(label) {
				sensitiveValue = true
			}
		}
		for k, item := range v {
			if secretKey(k) || (strings.EqualFold(k, "value") && sensitiveValue) {
				out[k] = "[redacted]"
			} else {
				out[k] = redact(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			switch item.(type) {
			case map[string]any, []any:
				out[i] = redact(item)
			default:
				// Unlabelled array elements may be credentials or command arguments.
				out[i] = "[hidden]"
			}
		}
		return out
	case string:
		// Embedded profiles cannot be safely inspected using JSON field names.
		if strings.Contains(v, "<") || strings.Contains(v, "-----BEGIN ") {
			return "[embedded content hidden]"
		}
		var nested any
		if json.Unmarshal([]byte(v), &nested) == nil {
			switch nested.(type) {
			case map[string]any, []any:
				return redact(nested)
			}
		}
	}
	return value
}

func secretKey(key string) bool {
	lower := strings.ToLower(key)
	for _, word := range []string{"password", "secret", "token", "apikey", "api_key", "key", "credential", "private", "certificate"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// Only explicit paths are accepted; new operations require review here.
var allowed = map[string]bool{
	"jc users list": true, "jc devices list": true, "jc insights query": true,
	"jc users create": true, "jc users update": true, "jc users delete": true,
	"jc users lock": true, "jc users unlock": true, "jc users reset-password": true,
	"jc users reset-mfa": true, "jc graph bind": true, "jc graph unbind": true,
	"jc recipe run": true, "jc bundle apply": true,
	"jc devices update": true, "jc devices delete": true,
	"jc devices settings sign-in set": true, "jc devices settings password-sync set": true,
	"jc org update": true, "jc workflows create": true,
	"jc iplists create": true, "jc iplists update": true, "jc iplists delete": true,
	"jc policies create": true, "jc policies update": true, "jc policies delete": true,
	"jc apple-mdm payloads create-policy":  true,
	"jc windows-mdm oma-uri create-policy": true, "jc windows-mdm registry create-policy": true,
	"local bookmarks": true,
}

// Check denies unknown actions and refuses tenant writes without a classified session.
func (s *Session) Check(a Action) error {
	path := strings.Join(a.Argv, " ")
	if !allowed[path] {
		return errors.New("action is not allowlisted")
	}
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
