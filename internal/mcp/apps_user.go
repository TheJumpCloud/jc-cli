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

//go:embed apps_html/user.html
var userHTML string

const (
	userViewResourceURI = "ui://jc/user"

	// Cap on recent events fetched per user to keep the payload bounded;
	// 50 covers a reasonable activity timeline without dragging the call.
	userViewRecentEventsLimit = 50
)

// userViewArgs is the tool input. Single required field — the user
// identifier accepts username, email, or 24-char hex ID.
type userViewArgs struct {
	// User is the JumpCloud user to inspect: username, email, or ID.
	User string `json:"user" jsonschema:"JumpCloud user to inspect (username, email, or 24-char hex ID)."`
}

// userViewData is the payload pushed to the app iframe. Mirrors the
// dashboard's layout: a header section, structured slices for the
// per-card UI, and a Warnings list when a sub-fetch failed but the
// overall view is still useful.
type userViewData struct {
	User   userHeader       `json:"user"`
	MFA    userMFA          `json:"mfa_enrollment"`
	Groups []usergroups.Ref `json:"groups"`
	// GroupsUnavailable: the group lookup failed, so an empty Groups means
	// "unknown", not "no memberships".
	GroupsUnavailable bool         `json:"groups_unavailable,omitempty"`
	SSHKeys           []userSSHKey `json:"ssh_keys"`
	// SSHKeysUnavailable: the fetch failed or no key record could be read,
	// so an empty SSHKeys means "unknown", not "no keys".
	SSHKeysUnavailable bool              `json:"ssh_keys_unavailable,omitempty"`
	RecentEvents       []json.RawMessage `json:"recent_events"`
	// RecentEventsUnavailable: the events query failed, so an empty
	// RecentEvents means "unknown", not "no activity" (which would read as a
	// dormant account in an access review).
	RecentEventsUnavailable bool     `json:"recent_events_unavailable,omitempty"`
	Warnings                []string `json:"warnings,omitempty"`
}

type userHeader struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Firstname  string `json:"firstname,omitempty"`
	Lastname   string `json:"lastname,omitempty"`
	Department string `json:"department,omitempty"`
	Activated  bool   `json:"activated"`
	Suspended  bool   `json:"suspended"`
	// AccountLocked is emitted as "account_locked", matching what users_get
	// and users_search call the same fact.
	//
	// It was "locked" — both snake_case, so the documented camelCase/snake_case
	// split (API passthrough vs jc projection) did not explain it. It was just
	// a rename, and a dangerous one: a caller who learned account_locked from
	// users_get reads undefined here, which is falsy, so a lock check reports
	// NOT LOCKED on a locked account. Same failure as user_view.mfa, on
	// another security-relevant boolean.
	AccountLocked bool   `json:"account_locked"`
	Created       string `json:"created,omitempty"`
	LastLogin     string `json:"last_login,omitempty"`
	Description   string `json:"description,omitempty"`
}

// userMFA is emitted as "mfa_enrollment", NOT "mfa".
//
// users_get and users_search already return an `mfa` key carrying
// {configured, exclusion}. This projection's `mfa` carried
// {totp_enabled, status} — the same key name, no overlapping sub-keys. A
// caller reading user.mfa.configured against this payload got undefined, which
// is falsy, so an MFA check silently read as NOT CONFIGURED. Worse than a
// rename, which fails loudly on a missing key.
//
// The name matches the API's own mfaEnrollment, which is where status comes
// from.
type userMFA struct {
	TOTPEnabled bool   `json:"totp_enabled"`
	Status      string `json:"status,omitempty"` // ENROLLED / NOT_ENROLLED / etc.
}

type userSSHKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CreatedDate string `json:"create_date,omitempty"`
	// PublicKeyPreview is a short, safe-to-display fragment (algorithm prefix
	// + first dozen chars of the key blob). Full keys aren't sent to the
	// iframe — they aren't secrets per se but they're long and noisy.
	PublicKeyPreview string `json:"public_key_preview,omitempty"`
}

// fetchUserViewData runs the parallel API calls behind user_view and
// aggregates them into a single payload. Best-effort for sub-fetches:
// a transient failure on groups or ssh keys lands as a Warning rather
// than blocking the whole view.
func fetchUserViewData(ctx context.Context, args userViewArgs) (*userViewData, error) {
	if args.User == "" {
		return nil, fmt.Errorf("user is required")
	}

	v1, err := newV1ClientFunc()
	if err != nil {
		return nil, fmt.Errorf("v1 client: %w", err)
	}

	// Resolve identifier first — every subsequent call needs the ID.
	id, err := resolveV1(ctx, v1, args.User, resolve.UserConfig)
	if err != nil {
		return nil, fmt.Errorf("resolving user %q: %w", args.User, err)
	}

	// Fetch user detail synchronously before fanning out: the events filter
	// needs the canonical `username` (not the caller's raw input which may
	// be an email or hex ID), and the cost is one cheap GET — keeps the
	// downstream goroutines correct without resorting to channels.
	rawUser, err := v1.Get(ctx, "/systemusers/"+id)
	if err != nil {
		return nil, fmt.Errorf("fetching user %q: %w", args.User, err)
	}
	var u struct {
		ID            string `json:"_id"`
		Username      string `json:"username"`
		Email         string `json:"email"`
		Firstname     string `json:"firstname"`
		Lastname      string `json:"lastname"`
		Department    string `json:"department"`
		Description   string `json:"description"`
		Activated     bool   `json:"activated"`
		Suspended     bool   `json:"suspended"`
		AccountLocked bool   `json:"account_locked"`
		TOTPEnabled   bool   `json:"totp_enabled"`
		Created       string `json:"created"`
		MFA           struct {
			Configured bool `json:"configured"`
		} `json:"mfa"`
	}
	if err := json.Unmarshal(rawUser, &u); err != nil {
		return nil, fmt.Errorf("parsing user %q: %w", args.User, err)
	}
	mfaStatus := "NOT_ENROLLED"
	if u.TOTPEnabled || u.MFA.Configured {
		mfaStatus = "ENROLLED"
	}

	var (
		mu       sync.Mutex
		data     userViewData
		warnings []string
	)
	addWarning := func(msg string) {
		mu.Lock()
		warnings = append(warnings, msg)
		mu.Unlock()
	}

	data.User = userHeader{
		ID: u.ID, Username: u.Username, Email: u.Email,
		Firstname: u.Firstname, Lastname: u.Lastname,
		Department: u.Department, Description: u.Description,
		Activated: u.Activated, Suspended: u.Suspended, AccountLocked: u.AccountLocked,
		Created: u.Created,
	}
	data.MFA = userMFA{TOTPEnabled: u.TOTPEnabled, Status: mfaStatus}

	var wg sync.WaitGroup

	// Group memberships via the V2 graph: user → user_group.
	wg.Add(1)
	go func() {
		defer wg.Done()
		v2, err := newV2ClientFunc()
		if err != nil {
			addWarning(fmt.Sprintf("v2 client: %v", err))
			mu.Lock()
			data.GroupsUnavailable = true
			mu.Unlock()
			return
		}
		// User → user_group uses the membership endpoint, not graph
		// associations (the membership endpoint is what the registry
		// MemberOfTarget points at and the V1 user-groups endpoint
		// returns).
		groups, gerr := usergroups.Resolve(ctx, v2, usergroups.UserMemberOfPath(id), addWarning)
		if gerr != nil {
			// Warn and leave the section empty, matching every other
			// section in this view: one failed lookup must not fail the
			// whole record.
			addWarning(gerr.Error())
			mu.Lock()
			data.GroupsUnavailable = true
			mu.Unlock()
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

	// SSH keys.
	wg.Add(1)
	go func() {
		defer wg.Done()
		result, err := v1.ListAll(ctx, "/systemusers/"+id+"/sshkeys", api.ListOptions{})
		if err != nil {
			addWarning(fmt.Sprintf("ssh keys: %v", err))
			mu.Lock()
			data.SSHKeysUnavailable = true
			mu.Unlock()
			return
		}
		keys := make([]userSSHKey, 0, len(result.Data))
		unreadable := 0
		for _, raw := range result.Data {
			var k struct {
				ID         string `json:"id"`
				Name       string `json:"name"`
				PublicKey  string `json:"public_key"`
				CreateDate string `json:"create_date"`
			}
			if err := json.Unmarshal(raw, &k); err != nil {
				unreadable++
				continue
			}
			keys = append(keys, userSSHKey{
				ID: k.ID, Name: k.Name, CreatedDate: k.CreateDate,
				PublicKeyPreview: previewSSHKey(k.PublicKey),
			})
		}
		if w := unreadableWarning("ssh keys", unreadable, len(result.Data), "the key list is incomplete"); w != "" {
			addWarning(w)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i].Name < keys[j].Name })
		mu.Lock()
		data.SSHKeys = keys
		data.SSHKeysUnavailable = unreadable > 0 && len(keys) == 0
		mu.Unlock()
	}()

	// Recent insights events: last 30d, filtered to this user.
	wg.Add(1)
	go func() {
		defer wg.Done()
		insights, err := newInsightsClientFunc()
		if err != nil {
			addWarning(fmt.Sprintf("insights client: %v", err))
			mu.Lock()
			data.RecentEventsUnavailable = true
			mu.Unlock()
			return
		}
		// Filter by the canonical username from the resolved user record —
		// args.User may be an email or hex ID, neither of which match
		// `initiated_by.username` in Insights.
		username := u.Username
		now := nowFunc().UTC()
		query := api.InsightsQuery{
			Service:   "all",
			StartTime: now.Add(-30 * 24 * time.Hour).Format(time.RFC3339),
			EndTime:   now.Format(time.RFC3339),
			SearchTermFilter: map[string]any{
				"initiated_by.username": username,
			},
		}
		result, err := insights.QueryEvents(ctx, query, api.InsightsQueryOptions{
			Limit: userViewRecentEventsLimit,
			Sort:  "-timestamp",
		})
		if err != nil {
			addWarning(fmt.Sprintf("recent events: %v", err))
			mu.Lock()
			data.RecentEventsUnavailable = true
			mu.Unlock()
			return
		}
		mu.Lock()
		data.RecentEvents = result.Data
		mu.Unlock()
	}()

	wg.Wait()

	// Set last_login from the most recent event if we got any.
	if len(data.RecentEvents) > 0 {
		var first struct {
			Timestamp string `json:"timestamp"`
		}
		if json.Unmarshal(data.RecentEvents[0], &first) == nil {
			data.User.LastLogin = first.Timestamp
		}
	}

	if len(warnings) > 0 {
		data.Warnings = warnings
	}

	// If the header never populated, the user truly couldn't be fetched —
	// surface that as an error rather than returning an empty card.
	if data.User.ID == "" && data.User.Username == "" {
		return nil, fmt.Errorf("could not fetch user %q: %s", args.User, strings.Join(warnings, "; "))
	}

	return &data, nil
}

// previewSSHKey returns a short, safe-to-render fragment of the public key
// (algorithm + first 12 chars of the body) so the UI can show "ssh-ed25519
// AAAAC3NzaC1lZDI1…" without wall-of-text. Full keys are still publicly
// shareable but are noisy; truncating here keeps the panel scannable.
func previewSSHKey(pub string) string {
	if pub == "" {
		return ""
	}
	const bodyLen = 12
	// Public keys are "<algo> <body> [comment]". Split on the first space.
	for i := 0; i < len(pub); i++ {
		if pub[i] == ' ' {
			algo := pub[:i]
			rest := pub[i+1:]
			body := rest
			if len(body) > bodyLen {
				body = body[:bodyLen]
			}
			return algo + " " + body + "…"
		}
	}
	if len(pub) > bodyLen+8 {
		return pub[:bodyLen+8] + "…"
	}
	return pub
}

// registerUserView wires the user_view MCP App: typed tool + ui:// resource.
// Lives outside appSpecs because the tool takes typed input; uses
// registerTypedAppTool to share the wrap-fetch / errorResult / jsonResult
// + resource-handler boilerplate with the other typed apps.
func (s *Server) registerUserView() {
	registerTypedAppTool(s, typedAppSpec[userViewArgs]{
		Name: "user_view",
		Description: "Show an interactive JumpCloud user profile. The response is NESTED, not flat: user{id, username, email, firstname, lastname, activated, suspended, account_locked, created}, then mfa_enrollment, groups, ssh_keys and recent_events alongside it. There is no single `status` field — it is decomposed into the activated / suspended / account_locked booleans, so test those rather than looking for a status string. Contents: header (username, email, status badges), MFA enrollment (as mfa_enrollment — deliberately NOT `mfa`, which users_get uses for a different shape, {configured, exclusion}), group memberships with resolved names, SSH keys, and recent auth events. " +
			"Field names here are snake_case: this is a jc-shaped projection, not an API passthrough. The passthrough tools (devices_search, users_get, users_search) return JumpCloud's own camelCase (displayName, serialNumber, lastContact) for the same facts. That split is deliberate — camelCase means the API said it, snake_case means jc composed it — but it does mean the same fact is spelled two ways depending on which tool you asked. " +
			"Required input: user (username, email, or ID). Renders as a rich profile in MCP App-capable hosts; returns the same data as JSON when rendering isn't supported.",
		ResourceURI:         userViewResourceURI,
		ResourceName:        "User Profile App",
		ResourceDescription: "Interactive JumpCloud user profile (groups, SSH keys, MFA, recent events)",
		HTML:                userHTML,
		Handler: func(ctx context.Context, args userViewArgs) (any, error) {
			return fetchUserViewData(ctx, args)
		},
	})
}
