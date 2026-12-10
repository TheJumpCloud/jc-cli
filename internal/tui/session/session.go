// Package session defines the TUI's session and authorization boundary.
package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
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

// Only explicit paths are accepted; new operations require review here.
var allowed = map[string]bool{
	"jc users list": true, "jc devices list": true, "jc insights query": true,
	"jc users create": true, "jc users update": true, "jc users delete": true,
	"jc users lock": true, "jc users unlock": true, "jc users reset-password": true,
	"jc users reset-mfa": true, "jc graph bind": true, "jc graph unbind": true,
	"jc recipe run":   true,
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
	if s == nil || s.options.Profile == "" || s.options.Lookup == nil {
		return errors.New("missing session or command classification")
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
			return errors.New("profile does not permit tenant writes")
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
