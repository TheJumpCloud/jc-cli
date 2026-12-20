package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/TheJumpCloud/jc-cli/internal/accessreq"
	"os"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/aiready"
	"github.com/TheJumpCloud/jc-cli/internal/alert"
	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
	"github.com/TheJumpCloud/jc-cli/internal/appupdate"
	"github.com/TheJumpCloud/jc-cli/internal/command"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/healthrule"
	"github.com/TheJumpCloud/jc-cli/internal/notification"
	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/report"
	"github.com/TheJumpCloud/jc-cli/internal/resolve"
	"github.com/TheJumpCloud/jc-cli/internal/role"
	"github.com/TheJumpCloud/jc-cli/internal/savedview"
	"github.com/TheJumpCloud/jc-cli/internal/search"
	"github.com/TheJumpCloud/jc-cli/internal/serviceaccount"
	"github.com/TheJumpCloud/jc-cli/internal/simulator"
	"github.com/TheJumpCloud/jc-cli/internal/version"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Client factory vars for test injection.
var (
	newV1ClientFunc       = func() (*api.V1Client, error) { return api.NewV1Client() }
	newV2ClientFunc       = func() (*api.V2Client, error) { return api.NewV2Client() }
	newInsightsClientFunc = func() (*api.InsightsClient, error) { return api.NewInsightsClient() }
)

// --- Input types for typed tools ---

type listInput struct {
	Limit  int      `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
	Sort   string   `json:"sort,omitempty" jsonschema:"Field to sort by. Prefix with - for descending (e.g. -created)"`
	Filter []string `json:"filter,omitempty" jsonschema:"Filter expressions (e.g. field=value)"`
}

type getInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the resource"`
}

type userCreateInput struct {
	Username   string `json:"username" jsonschema:"Username"`
	Email      string `json:"email" jsonschema:"Email address"`
	Firstname  string `json:"firstname,omitempty" jsonschema:"First name"`
	Lastname   string `json:"lastname,omitempty" jsonschema:"Last name"`
	Department string `json:"department,omitempty" jsonschema:"Department"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the user. Without it a plan is returned."`
}

type userUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Username or ID of the user to update"`
	Email      string `json:"email,omitempty" jsonschema:"New email address"`
	Firstname  string `json:"firstname,omitempty" jsonschema:"New first name"`
	Lastname   string `json:"lastname,omitempty" jsonschema:"New last name"`
	Department string `json:"department,omitempty" jsonschema:"New department"`
	JobTitle   string `json:"jobTitle,omitempty" jsonschema:"New job title"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute the update. Without this the tool returns a plan."`
}

type destructiveInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the resource"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type membershipInput struct {
	Group      string `json:"group" jsonschema:"Group name or ID"`
	Member     string `json:"member" jsonschema:"User or device name or ID to add/remove"`
	MemberType string `json:"member_type" jsonschema:"Type of member: user or device"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type insightsQueryInput struct {
	Service   string `json:"service" jsonschema:"Event service to query (sso/radius/ldap/user_portal/admin/mdm/directory/software/systems/password_manager/all)"`
	Last      string `json:"last,omitempty" jsonschema:"Time range shortcut (24h/7d/30d/1m)"`
	Start     string `json:"start,omitempty" jsonschema:"Start time (RFC 3339 or YYYY-MM-DD)"`
	End       string `json:"end,omitempty" jsonschema:"End time (RFC 3339 or YYYY-MM-DD)"`
	EventType string `json:"event_type,omitempty" jsonschema:"Filter by event type (e.g. sso_auth_failed)"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum events to return (0 = all)"`
}

type insightsCountInput struct {
	Service   string `json:"service" jsonschema:"Event service to query"`
	Last      string `json:"last,omitempty" jsonschema:"Time range shortcut (24h/7d/30d/1m)"`
	Start     string `json:"start,omitempty" jsonschema:"Start time (RFC 3339 or YYYY-MM-DD)"`
	End       string `json:"end,omitempty" jsonschema:"End time (RFC 3339 or YYYY-MM-DD)"`
	EventType string `json:"event_type,omitempty" jsonschema:"Filter by event type"`
}

type commandRunInput struct {
	Command string `json:"command" jsonschema:"Command name or ID to run"`
	Target  string `json:"target" jsonschema:"Device hostname/ID or device group name/ID to run on"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type recipeRunInput struct {
	Name    string            `json:"name" jsonschema:"Recipe name to run"`
	Params  map[string]string `json:"params,omitempty" jsonschema:"Recipe parameters as key-value pairs"`
	Execute bool              `json:"execute,omitempty" jsonschema:"Set to true to actually execute the recipe steps. Without this the tool returns a plan preview (rendered commands per step) and never calls the JumpCloud API. Execute: true routes through the step-up auth gate just like users_delete and other destructive ops."`
}

type authPolicyCreateInput struct {
	Name       string `json:"name" jsonschema:"Policy name"`
	Type       string `json:"type,omitempty" jsonschema:"Policy type (e.g. user_portal, admin)"`
	Conditions string `json:"conditions,omitempty" jsonschema:"Conditions tree as raw JSON string"`
	MFA        bool   `json:"mfa,omitempty" jsonschema:"Require MFA for this policy"`
	Disabled   bool   `json:"disabled,omitempty" jsonschema:"Create in disabled state"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the authentication policy. Without it a plan is returned."`
}

type authPolicyUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Policy name or ID to update"`
	Name       string `json:"name,omitempty" jsonschema:"New policy name"`
	Conditions string `json:"conditions,omitempty" jsonschema:"New conditions tree as raw JSON"`
	Disabled   *bool  `json:"disabled,omitempty" jsonschema:"Set to true to disable or false to enable"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type simulateInput struct {
	Policy   string `json:"policy" jsonschema:"Policy name or ID to simulate"`
	User     string `json:"user" jsonschema:"User name or ID"`
	IP       string `json:"ip,omitempty" jsonschema:"Source IP address"`
	Device   string `json:"device,omitempty" jsonschema:"Device name or ID"`
	Location string `json:"location,omitempty" jsonschema:"Country code (e.g. US, DE)"`
}

type blastRadiusInput struct {
	Policy string `json:"policy" jsonschema:"Policy name or ID"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum number of affected users to return (default 100)"`
}

type ipListCreateInput struct {
	Name        string   `json:"name" jsonschema:"IP list name"`
	Description string   `json:"description,omitempty" jsonschema:"IP list description"`
	IPs         []string `json:"ips" jsonschema:"IP entries (single IPs, CIDR ranges, IP ranges)"`
	Execute     bool     `json:"execute,omitempty" jsonschema:"Set true to actually create the IP list. Without it a plan is returned."`
}

type ipListUpdateInput struct {
	Identifier  string   `json:"identifier" jsonschema:"IP list name or ID to update"`
	Name        string   `json:"name,omitempty" jsonschema:"New IP list name"`
	Description string   `json:"description,omitempty" jsonschema:"New description"`
	IPs         []string `json:"ips,omitempty" jsonschema:"New IP entries (replaces existing)"`
	Execute     bool     `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type identityProviderCreateInput struct {
	Name         string `json:"name" jsonschema:"Identity provider name"`
	Type         string `json:"type" jsonschema:"Provider type (OIDC, GOOGLE, OKTA, AZURE)"`
	ClientID     string `json:"clientId" jsonschema:"OIDC client ID"`
	ClientSecret string `json:"clientSecret" jsonschema:"OIDC client secret"`
	URL          string `json:"url" jsonschema:"OIDC issuer URL"`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the identity provider. Without it a plan is returned."`
}

type identityProviderUpdateInput struct {
	Identifier   string `json:"identifier" jsonschema:"Identity provider name or ID to update"`
	Name         string `json:"name,omitempty" jsonschema:"New provider name"`
	Type         string `json:"type,omitempty" jsonschema:"New provider type (OIDC, GOOGLE, OKTA, AZURE)"`
	ClientID     string `json:"clientId,omitempty" jsonschema:"New OIDC client ID"`
	ClientSecret string `json:"clientSecret,omitempty" jsonschema:"New OIDC client secret"`
	URL          string `json:"url,omitempty" jsonschema:"New OIDC issuer URL"`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set true to execute the update"`
}

type saasCreateInput struct {
	CatalogAppID      string `json:"catalog_app_id" jsonschema:"Catalog application ID"`
	Status            string `json:"status,omitempty" jsonschema:"Application status (APPROVED, UNAPPROVED, IGNORED)"`
	AccessRestriction string `json:"access_restriction,omitempty" jsonschema:"Access restriction (DEFAULT_ACTION, NO_ACTION, BLOCK, DISMISSIBLE_WARNING)"`
	Execute           bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the SaaS application. Without it a plan is returned."`
}

type saasUpdateInput struct {
	Identifier        string `json:"identifier" jsonschema:"Catalog app ID or hex ID of the SaaS application to update"`
	Status            string `json:"status,omitempty" jsonschema:"New status (APPROVED, UNAPPROVED, IGNORED)"`
	AccessRestriction string `json:"access_restriction,omitempty" jsonschema:"New access restriction"`
	Execute           bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type saasAccountInput struct {
	Identifier string `json:"identifier" jsonschema:"Catalog app ID or hex ID of the parent SaaS application"`
	AccountID  string `json:"account_id" jsonschema:"Account ID"`
}

type saasAccountDeleteInput struct {
	Identifier string `json:"identifier" jsonschema:"Catalog app ID or hex ID of the parent SaaS application"`
	AccountID  string `json:"account_id" jsonschema:"Account ID to delete"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type saasUsageInput struct {
	Identifier string `json:"identifier" jsonschema:"Catalog app ID or hex ID of the SaaS application"`
	DayCount   int    `json:"day_count,omitempty" jsonschema:"Number of days of usage data (default 30)"`
}

type saasCatalogInput struct {
	CatalogAppID string `json:"catalog_app_id" jsonschema:"Catalog application ID (e.g. jumpcloud, slack)"`
}

type accessRequestCreateInput struct {
	User         string `json:"user" jsonschema:"User name or ID"`
	Device       string `json:"device" jsonschema:"Device name or ID"`
	Expiry       string `json:"expiry" jsonschema:"Expiry time in RFC 3339 format"`
	Sudo         bool   `json:"sudo,omitempty" jsonschema:"Enable sudo access"`
	SudoNoPasswd bool   `json:"sudo_nopasswd,omitempty" jsonschema:"Enable passwordless sudo"`
	Remarks      string `json:"remarks,omitempty" jsonschema:"Optional remarks"`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the access request. Without it a plan is returned."`
}

type accessRequestUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Access request ID"`
	Expiry     string `json:"expiry,omitempty" jsonschema:"New expiry time in RFC 3339 format"`
	Remarks    string `json:"remarks,omitempty" jsonschema:"New remarks"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type accessRequestRevokeInput struct {
	Identifier string `json:"identifier" jsonschema:"Access request ID to revoke"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type softwareCreateInput struct {
	Name     string `json:"name" jsonschema:"Display name for the software app"`
	Settings string `json:"settings,omitempty" jsonschema:"Package settings as raw JSON array"`
	Execute  bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the software app. Without it a plan is returned."`
}

type softwareUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Software app name or ID to update"`
	Name       string `json:"name,omitempty" jsonschema:"New display name"`
	Settings   string `json:"settings,omitempty" jsonschema:"New package settings as raw JSON array"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type assetCreateInput struct {
	Fields  map[string]string `json:"fields" jsonschema:"Field values as key-value pairs (e.g. Name, Serial Number, Status, Tag)"`
	Execute bool              `json:"execute,omitempty" jsonschema:"Set true to actually create the asset. Without it a plan is returned."`
}

type assetUpdateInput struct {
	Identifier string            `json:"identifier" jsonschema:"Asset name or ID to update"`
	Fields     map[string]string `json:"fields" jsonschema:"Field values to update as key-value pairs"`
	Execute    bool              `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type ldapCreateInput struct {
	Name                         string `json:"name" jsonschema:"LDAP server name"`
	UserLockoutAction            string `json:"user_lockout_action,omitempty" jsonschema:"Action on user lockout"`
	UserPasswordExpirationAction string `json:"user_password_expiration_action,omitempty" jsonschema:"Action on password expiration"`
	Execute                      bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the LDAP server. Without it a plan is returned."`
}

type ldapUpdateInput struct {
	Identifier                   string `json:"identifier" jsonschema:"LDAP server name or ID to update"`
	Name                         string `json:"name,omitempty" jsonschema:"New server name"`
	UserLockoutAction            string `json:"user_lockout_action,omitempty" jsonschema:"New lockout action"`
	UserPasswordExpirationAction string `json:"user_password_expiration_action,omitempty" jsonschema:"New password expiration action"`
	Execute                      bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type adCreateInput struct {
	Domain  string `json:"domain" jsonschema:"Active Directory domain name"`
	UseCase string `json:"use_case,omitempty" jsonschema:"Integration use case"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the Active Directory integration. Without it a plan is returned."`
}

type adUpdateInput struct {
	Identifier    string `json:"identifier" jsonschema:"AD domain or ID to update"`
	UseCase       string `json:"use_case,omitempty" jsonschema:"New use case"`
	GroupsEnabled *bool  `json:"groups_enabled,omitempty" jsonschema:"Enable or disable group sync"`
	Execute       bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type adminCreateInput struct {
	Email     string `json:"email" jsonschema:"Administrator email address"`
	Role      string `json:"role,omitempty" jsonschema:"Admin role (e.g. Administrator, Manager, Read Only)"`
	EnableMFA bool   `json:"enable_mfa,omitempty" jsonschema:"Enable multi-factor authentication"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the administrator. Without it a plan is returned."`
}

type adminUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Admin email or ID to update"`
	Role       string `json:"role,omitempty" jsonschema:"New admin role"`
	EnableMFA  *bool  `json:"enable_mfa,omitempty" jsonschema:"Set to true to enable MFA or false to disable"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type planInput struct {
	Command string `json:"command" jsonschema:"A jc command string to preview (e.g. users delete jdoe)"`
}

type explainInput struct {
	Command string `json:"command" jsonschema:"A jc command string to explain (e.g. users delete jdoe)"`
}

type searchInput struct {
	Term  string `json:"term" jsonschema:"Search term to match across multiple fields"`
	Limit int    `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
	Sort  string `json:"sort,omitempty" jsonschema:"Field to sort by. Prefix with - for descending"`
}

type deviceUpdateInput struct {
	Identifier                     string `json:"identifier" jsonschema:"Device hostname or ID to update"`
	DisplayName                    string `json:"displayName,omitempty" jsonschema:"New display name"`
	AllowSshPasswordAuthentication *bool  `json:"allowSshPasswordAuthentication,omitempty" jsonschema:"Allow SSH password auth"`
	AllowSshRootLogin              *bool  `json:"allowSshRootLogin,omitempty" jsonschema:"Allow SSH root login"`
	AllowMultiFactorAuthentication *bool  `json:"allowMultiFactorAuthentication,omitempty" jsonschema:"Allow multi-factor auth"`
	AllowPublicKeyAuthentication   *bool  `json:"allowPublicKeyAuthentication,omitempty" jsonschema:"Allow public key auth"`
	Execute                        bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type commandCreateInput struct {
	Name        string `json:"name" jsonschema:"Command name"`
	Command     string `json:"command" jsonschema:"Command body to execute"`
	CommandType string `json:"command_type" jsonschema:"Command type: linux, mac, windows"`
	Shell       string `json:"shell,omitempty" jsonschema:"Windows shell: powershell or cmd (windows commands only; defaults to powershell)"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the command. Without it a plan is returned."`
}

type commandUpdateInput struct {
	Identifier  string `json:"identifier" jsonschema:"Command name or ID to update"`
	Name        string `json:"name,omitempty" jsonschema:"New command name"`
	Command     string `json:"command,omitempty" jsonschema:"New command body"`
	CommandType string `json:"command_type,omitempty" jsonschema:"New command type: linux, mac, windows"`
	Shell       string `json:"shell,omitempty" jsonschema:"Windows shell: powershell or cmd (windows commands only)"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type resultsInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the resource to get results for"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
	Sort       string `json:"sort,omitempty" jsonschema:"Field to sort by. Prefix with - for descending"`
}

// commandResultsDefaultLimit bounds commands_results when no limit is given,
// so a command run fleet-wide does not return thousands of results.
// commandResultsMaxLimit is the most one call may ask for. With the field
// cap shrinking to fit (commandResultsResult), that many results of ordinary
// output stay under maxResultBytes; output dense in characters JSON escapes
// (<, >, &, control codes) can still exceed it, and is then refused cleanly.
const (
	commandResultsDefaultLimit = 10
	commandResultsMaxLimit     = 50
)

type commandResultsInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the command"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of results to return: default 10, at most 50. Results are newest first"`
	Sort       string `json:"sort,omitempty" jsonschema:"Optional result field to sort by instead of newest first, e.g. exitCode. Prefix with - for descending. Applied before limit; it reads every result, so it is refused for commands with over 1000 results. system sorts by hostname and is refused over 100 devices; systemId sorts by device ID"`
}

type policyCreateInput struct {
	Name       string `json:"name" jsonschema:"Policy name"`
	TemplateID string `json:"template_id" jsonschema:"Policy template ID"`
	Values     string `json:"values,omitempty" jsonschema:"Policy values as raw JSON object"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the policy. Without it a plan is returned."`
}

type policyUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Policy name or ID to update"`
	Name       string `json:"name,omitempty" jsonschema:"New policy name"`
	Values     string `json:"values,omitempty" jsonschema:"New policy values as raw JSON object"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type groupCreateInput struct {
	Name        string `json:"name" jsonschema:"Group name"`
	Description string `json:"description,omitempty" jsonschema:"Group description"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the group. Without it a plan is returned."`
}

type groupUpdateInput struct {
	Identifier  string `json:"identifier" jsonschema:"Group name or ID to update"`
	Name        string `json:"name,omitempty" jsonschema:"New group name"`
	Description string `json:"description,omitempty" jsonschema:"New group description"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type appCreateInput struct {
	Name         string `json:"name" jsonschema:"Catalog connector key, NOT a title: bookmark for a plain link, or a connector key from app_templates (e.g. slack). Any other value is rejected."`
	DisplayLabel string `json:"display_label,omitempty" jsonschema:"Title shown to users in the User Portal"`
	SsoURL       string `json:"sso_url,omitempty" jsonschema:"URL the app opens (bookmark apps)"`
	SsoType      string `json:"sso_type,omitempty" jsonschema:"Ignored. The SSO type follows from the connector named in name."`
	Config       string `json:"config,omitempty" jsonschema:"SSO configuration as a JSON object: becomes the app's config field. Do not wrap it in another {\"config\": ...}."`
	Fields       string `json:"fields,omitempty" jsonschema:"Other top-level app fields as a JSON object (not name, not config)"`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the SSO application. Without it a plan is returned."`
}

type accessRequestFindInput struct {
	User   string `json:"user" jsonschema:"User name, email or 24-character id"`
	Device string `json:"device" jsonschema:"Device hostname, display name or 24-character id"`
	State  string `json:"state" jsonschema:"Request state. Values unverified; candidates: pending, granted, revoked, expired, denied"`
}

type appUpdateInput struct {
	Identifier   string `json:"identifier" jsonschema:"Application title (display label), connector key, or ID"`
	Name         string `json:"name,omitempty" jsonschema:"Not supported: the name is the catalog connector key and cannot be changed. Use display_label to change the title."`
	DisplayLabel string `json:"display_label,omitempty" jsonschema:"New title shown to users in the User Portal"`
	Config       string `json:"config,omitempty" jsonschema:"SSO configuration keys as a JSON object; merged key by key into the app's existing config, other keys are kept. Do not wrap it in another {\"config\": ...}."`
	Fields       string `json:"fields,omitempty" jsonschema:"Other top-level app fields as a JSON object (not name, not config)"`
	AIReady      *bool  `json:"aiReady,omitempty" jsonschema:"Show the app as AI Ready in the User Portal (informational, grants no access). true is accepted only for an app with an MCP connection (an AI Gateway server assigned to it); otherwise JumpCloud rejects the update with an error."`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type systemInsightsListInput struct {
	Table    string   `json:"table" jsonschema:"System insights table name (e.g. os_version, disk_encryption, apps)"`
	SystemID string   `json:"system_id,omitempty" jsonschema:"Device hostname or ID to filter results"`
	Limit    int      `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
	Sort     string   `json:"sort,omitempty" jsonschema:"Field to sort by"`
	Filter   []string `json:"filter,omitempty" jsonschema:"Filter expressions (e.g. field=value)"`
}

type radiusCreateInput struct {
	Name           string `json:"name" jsonschema:"RADIUS server name"`
	SharedSecret   string `json:"shared_secret" jsonschema:"RADIUS shared secret"`
	AuthPort       int    `json:"auth_port,omitempty" jsonschema:"Authentication port (default 1812)"`
	AccountingPort int    `json:"accounting_port,omitempty" jsonschema:"Accounting port (default 1813)"`
	Execute        bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the RADIUS server. Without it a plan is returned."`
}

type radiusUpdateInput struct {
	Identifier     string `json:"identifier" jsonschema:"RADIUS server name or ID to update"`
	Name           string `json:"name,omitempty" jsonschema:"New server name"`
	SharedSecret   string `json:"shared_secret,omitempty" jsonschema:"New shared secret"`
	AuthPort       int    `json:"auth_port,omitempty" jsonschema:"New authentication port"`
	AccountingPort int    `json:"accounting_port,omitempty" jsonschema:"New accounting port"`
	Execute        bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type appleMDMCreateInput struct {
	Name    string `json:"name" jsonschema:"MDM configuration name"`
	OrgName string `json:"org_name,omitempty" jsonschema:"Organization name for the MDM certificate"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the Apple MDM configuration. Without it a plan is returned. This PROVISIONS AN MDM CERTIFICATE, so it is guarded like every other write."`
}

type appleMDMUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Apple MDM name or ID to update"`
	Name       string `json:"name,omitempty" jsonschema:"New MDM configuration name"`
	OrgName    string `json:"org_name,omitempty" jsonschema:"New organization name"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type policyGroupCreateInput struct {
	Name        string `json:"name" jsonschema:"Policy group name"`
	Description string `json:"description,omitempty" jsonschema:"Policy group description"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the policy group. Without it a plan is returned."`
}

type policyGroupUpdateInput struct {
	Identifier  string `json:"identifier" jsonschema:"Policy group name or ID to update"`
	Name        string `json:"name,omitempty" jsonschema:"New policy group name"`
	Description string `json:"description,omitempty" jsonschema:"New description"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type userStateCreateInput struct {
	User      string `json:"user" jsonschema:"User name or ID"`
	State     string `json:"state" jsonschema:"Target state: suspended or activated"`
	StartDate string `json:"start_date" jsonschema:"Date for state change (YYYY-MM-DD or RFC 3339)"`
	EndDate   string `json:"end_date,omitempty" jsonschema:"Optional end date to revert the state change"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set true to actually schedule the state change. Without it a plan is returned — a scheduled suspension is a future write, so it is guarded like an immediate one."`
}

type orgUpdateInput struct {
	ID           string `json:"id" jsonschema:"Organization ID"`
	Name         string `json:"name,omitempty" jsonschema:"New organization display name"`
	SettingsJSON string `json:"settings_json,omitempty" jsonschema:"Raw JSON for organization settings"`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type sshKeyAddInput struct {
	User      string `json:"user" jsonschema:"Username or ID of the user"`
	Name      string `json:"name" jsonschema:"Label for the SSH key"`
	PublicKey string `json:"public_key" jsonschema:"SSH public key string"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set true to actually add the key. Without it a plan is returned — an SSH key grants access, so it is guarded like every other write."`
}

type sshKeyDeleteInput struct {
	User    string `json:"user" jsonschema:"Username or ID of the user"`
	KeyID   string `json:"key_id" jsonschema:"SSH key ID to delete"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type duoCreateInput struct {
	Name    string `json:"name" jsonschema:"Duo account name"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the Duo account. Without it a plan is returned."`
}

type duoAppCreateInput struct {
	Account string `json:"account" jsonschema:"Duo account name or ID"`
	Name    string `json:"name" jsonschema:"Duo application name"`
	APIHost string `json:"api_host" jsonschema:"Duo API host"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set true to actually create the Duo application. Without it a plan is returned."`
}

type duoAppGetInput struct {
	Account string `json:"account" jsonschema:"Duo account name or ID"`
	AppID   string `json:"app_id" jsonschema:"Duo application ID"`
}

type duoAppDeleteInput struct {
	Account string `json:"account" jsonschema:"Duo account name or ID"`
	AppID   string `json:"app_id" jsonschema:"Duo application ID"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type softwareStatusesInput struct {
	Identifier string `json:"identifier" jsonschema:"Software app name or ID"`
}

type softwareReclaimInput struct {
	Identifier string `json:"identifier" jsonschema:"Software app name or ID"`
	DeviceID   string `json:"device_id" jsonschema:"Device hostname or ID"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type graphTraverseInput struct {
	From string `json:"from" jsonschema:"Source resource as type:name-or-id (e.g. user:jdoe, user_group:Engineering). Types: user, device, user_group, device_group, application"`
	To   string `json:"to" jsonschema:"Target resource type (e.g. application, system, user_group, active_directory, ldap_server)"`
}

type graphBindInput struct {
	From    string `json:"from" jsonschema:"Source resource as type:name-or-id (e.g. user_group:Engineering)"`
	To      string `json:"to" jsonschema:"Target resource as type:name-or-id (e.g. application:Slack)"`
	Execute bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type commandTriggerInput struct {
	TriggerName string `json:"trigger_name" jsonschema:"Name of the command trigger to fire"`
	Data        string `json:"data,omitempty" jsonschema:"Optional JSON payload to send with the trigger"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set true to actually fire the command trigger. Without it a plan is returned."`
}

type customEmailTypeInput struct {
	EmailType string `json:"email_type" jsonschema:"Custom email type (e.g. activate_user_custom, password_expiration)"`
}

type customEmailCreateInput struct {
	EmailType string `json:"email_type" jsonschema:"Custom email type (e.g. activate_user_custom, password_expiration)"`
	Subject   string `json:"subject" jsonschema:"Email subject line"`
	Title     string `json:"title,omitempty" jsonschema:"Email title"`
	Body      string `json:"body,omitempty" jsonschema:"Email body text"`
	Header    string `json:"header,omitempty" jsonschema:"Email header text"`
	Button    string `json:"button,omitempty" jsonschema:"Email button text"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type customEmailUpdateInput struct {
	EmailType string `json:"email_type" jsonschema:"Custom email type to update"`
	Subject   string `json:"subject,omitempty" jsonschema:"New email subject line"`
	Title     string `json:"title,omitempty" jsonschema:"New email title"`
	Body      string `json:"body,omitempty" jsonschema:"New email body text"`
	Header    string `json:"header,omitempty" jsonschema:"New email header text"`
	Button    string `json:"button,omitempty" jsonschema:"New email button text"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type customEmailDeleteInput struct {
	EmailType string `json:"email_type" jsonschema:"Custom email type to delete"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type sambaDomainGetInput struct {
	LDAPServer string `json:"ldap_server" jsonschema:"LDAP server name or ID"`
	DomainID   string `json:"domain_id" jsonschema:"Samba domain ID"`
}

type sambaDomainCreateInput struct {
	LDAPServer string `json:"ldap_server" jsonschema:"LDAP server name or ID"`
	Name       string `json:"name" jsonschema:"Samba domain workgroup name"`
	SID        string `json:"sid" jsonschema:"Samba domain security identifier"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type sambaDomainUpdateInput struct {
	LDAPServer string `json:"ldap_server" jsonschema:"LDAP server name or ID"`
	DomainID   string `json:"domain_id" jsonschema:"Samba domain ID"`
	Name       string `json:"name,omitempty" jsonschema:"New workgroup name"`
	SID        string `json:"sid,omitempty" jsonschema:"New security identifier"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type sambaDomainDeleteInput struct {
	LDAPServer string `json:"ldap_server" jsonschema:"LDAP server name or ID"`
	DomainID   string `json:"domain_id" jsonschema:"Samba domain ID"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to execute. Without this the tool returns a plan."`
}

type insightsDistinctInput struct {
	Service   string `json:"service" jsonschema:"Event service to query (sso/radius/ldap/user_portal/admin/mdm/directory/software/systems/password_manager/all)"`
	Field     string `json:"field" jsonschema:"Field to get distinct values for (e.g. event_type, initiated_by)"`
	Last      string `json:"last,omitempty" jsonschema:"Time range shortcut (24h/7d/30d/1m)"`
	Start     string `json:"start,omitempty" jsonschema:"Start time (RFC 3339 or YYYY-MM-DD)"`
	End       string `json:"end,omitempty" jsonschema:"End time (RFC 3339 or YYYY-MM-DD)"`
	EventType string `json:"event_type,omitempty" jsonschema:"Filter by event type"`
}

// registerTools adds MCP tools to the server.
func (s *Server) registerTools() {
	// ping: A simple health-check tool.
	s.addTool("jc_ping", "Check that the JC MCP server is running and authenticated, and report exactly which build is answering — version plus the git commit it was built from, and whether that working tree was dirty. Worth calling first when verifying a change: a report written against a stale binary looks identical to one written against the intended build.",
		func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			return textResult(fmt.Sprintf("jc MCP server %s is running", version.Describe())), nil, nil
		},
	)

	// --- Users tools ---
	s.registerUserTools()

	// --- Devices tools ---
	s.registerDeviceTools()

	// --- Groups tools ---
	s.registerGroupTools()

	// --- Insights tools ---
	s.registerInsightsTools()

	// --- Commands tools ---
	s.registerCommandTools()

	// --- Policies tools ---
	s.registerPolicyTools()

	// --- Auth Policies tools ---
	s.registerAuthPolicyTools()

	// --- IP Lists tools ---
	s.registerIPListTools()

	// --- Identity Provider tools ---
	s.registerIdentityProviderTools()

	// --- Software tools ---
	s.registerSoftwareTools()

	// --- Assets tools ---
	s.registerAssetsTools()

	// --- LDAP tools ---
	s.registerLDAPTools()

	// --- Active Directory tools ---
	s.registerADTools()
	s.registerADTranslationRuleTools()
	s.registerDeviceSettingsTools()
	s.registerPasswordPolicyTools()
	s.registerPasswordManagerTools()
	s.registerGoogleEMMTools()
	s.registerWorkdayTools()
	s.registerFeatureSettingsTools()
	s.registerAIGatewayTools()
	s.registerAccessCertTools()
	s.registerPrivilegedAccessTools()
	s.registerPrivilegedAccessWriteTools()
	s.registerAPIGapAreaTools()
	s.registerIdentityRiskTools()
	s.registerAppleMDMADETools()
	s.registerAppleMDMADEWriteTools()
	s.registerAppleMDMDeviceTools()
	s.registerAppleMDMDeviceActionTools()
	s.registerAgentsTools()
	s.registerAgentsWriteTools()
	s.registerPasswordVaultTools()
	s.registerPasswordVaultResourceTools()
	s.registerWorkflowTools()

	// --- Organization tools ---
	s.registerOrgTools()

	// --- Admin tools ---
	s.registerAdminTools()

	// --- Apps tools ---
	s.registerAppsTools()

	// --- Search tools ---
	s.registerSearchTools()

	// --- Reports tools ---
	s.registerReportTools()

	// --- Graph tools ---
	s.registerGraphTools()

	// --- System Insights tools ---
	s.registerSystemInsightsTools()

	// --- RADIUS tools ---
	s.registerRADIUSTools()

	// --- Policy Templates tools ---
	s.registerPolicyTemplateTools()

	// --- Apple MDM tools ---
	s.registerAppleMDMTools()

	// --- Policy Groups tools ---
	s.registerPolicyGroupTools()

	// --- User States tools ---
	s.registerUserStateTools()

	// --- G Suite tools ---
	s.registerGsuiteTools()

	// --- Office 365 tools ---
	s.registerOffice365Tools()

	// --- Duo tools ---
	s.registerDuoTools()

	// --- SaaS Management tools ---
	s.registerSaaSManagementTools()

	// --- Access Requests tools ---
	s.registerAccessRequestsTools()

	// --- Custom Emails tools ---
	s.registerCustomEmailTools()

	// --- App Templates tools ---
	s.registerAppTemplateTools()

	// --- Recipe tools ---
	s.registerRecipeTools()

	// --- Plan and explain tools ---
	s.registerMetaTools()

	// --- MCP App tools ---
	s.registerAppTools()
}

func (s *Server) registerUserTools() {
	addTypedTool(s, "users_list", "List all JumpCloud users. Returns user objects with fields like username, email, firstname, lastname, activated, suspended. Envelope: `returned` is how many are in this response; `total` is how many exist and is ABSENT when the API does not report one — do not read a missing total as zero, and do not page against `returned`. Field sets vary BETWEEN RECORDS of one response, because the API omits empty values per record: one user may carry public_key while the next omits the key entirely, and admin is present only on records that have one. Do not infer a schema from the first record — union the keys across all of them, and test a field's presence rather than assuming it.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/systemusers", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing users: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "users_get", "Get a single JumpCloud user by username or ID. Returns the full user object, and is AUTHORITATIVE for one user: A keyword search hits a different endpoint with a narrower projection and omits fields this returns, among them recoveryEmail and admin. Every field the two share holds the same value, so the difference is invisible to a value comparison — check this tool, not a keyword search, when a field is missing. CAUTION on `admin`: this returns an empty object for a non-admin while a keyword search omits the key entirely, so testing whether the key is PRESENT gives a different answer per tool for the same user. Read admin.id / admin.roleName instead; presence proves nothing.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/systemusers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting user: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "users_create", "Create a new JumpCloud user account — onboard a new hire, provision an employee, add a person to the directory. Requires username and email; optional firstname, lastname and department. Job title, employee identifier and custom attributes exist on the user object but are NOT settable at creation — apply them in a follow-up update, or read them back from the user record. The created user is unactivated until they set a password, so creating one does not by itself grant access.",
		func(ctx context.Context, req *mcp.CallToolRequest, args userCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]string{
				"username": args.Username,
				"email":    args.Email,
			}
			if args.Firstname != "" {
				body["firstname"] = args.Firstname
			}
			if args.Lastname != "" {
				body["lastname"] = args.Lastname
			}
			if args.Department != "" {
				body["department"] = args.Department
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "user", args.Username, "", body)
			}
			data, err := client.Create(ctx, "/systemusers", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating user: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "users_update", "Change an existing JumpCloud user — edit their profile, rename them, move them to another department, correct an email, change their job title. Only the fields you pass are changed. Set execute=true to apply; otherwise returns a plan of what would change.",
		func(ctx context.Context, req *mcp.CallToolRequest, args userUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]string{}
			if args.Email != "" {
				body["email"] = args.Email
			}
			if args.Firstname != "" {
				body["firstname"] = args.Firstname
			}
			if args.Lastname != "" {
				body["lastname"] = args.Lastname
			}
			if args.Department != "" {
				body["department"] = args.Department
			}
			if args.JobTitle != "" {
				body["jobTitle"] = args.JobTitle
			}
			if len(body) == 0 {
				return errorResult("no fields to update — provide at least one field (email, firstname, lastname, department, jobTitle)"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("update", "user", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/systemusers/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating user: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "users_delete", "Delete a JumpCloud user permanently — remove a user who left, offboard, deprovision, remove a leaver, terminate an account. This is DESTRUCTIVE and not reversible: the user, their group memberships and their bindings go with it. To disable access without losing the record, lock the account or schedule a suspend state instead. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "user", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/systemusers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting user: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("User %s deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "users_lock", "Lock a JumpCloud user account — blocks sign-in immediately while leaving the account, its groups and its bindings intact. Reversible. Locking is not deletion and not a group change: the account and every membership continue to exist. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("lock", "user", args.Identifier, id, nil)
			}
			_, err = client.Update(ctx, "/systemusers/"+id, map[string]bool{"account_locked": true})
			if err != nil {
				return errorResult(fmt.Sprintf("locking user: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("User %s locked successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "users_unlock", "Unlock a JumpCloud user account, restoring its ability to sign in after it was locked. It does not activate an account that never set a password, and does not clear a multi-factor lockout. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("unlock", "user", args.Identifier, id, nil)
			}
			_, err = client.Update(ctx, "/systemusers/"+id, map[string]bool{"account_locked": false})
			if err != nil {
				return errorResult(fmt.Sprintf("unlocking user: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("User %s unlocked successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "users_reset_mfa", "Reset MFA/TOTP enrollment for a JumpCloud user. The user will need to re-enroll. Set execute=true to reset; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("reset_mfa", "user", args.Identifier, id, nil)
			}
			_, err = client.Post(ctx, "/systemusers/"+id+"/resetmfa", map[string]bool{"exclusion": true})
			if err != nil {
				return errorResult(fmt.Sprintf("resetting MFA: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("MFA reset for user %s. User will need to re-enroll.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "users_reset_password", "Trigger a password reset email for a JumpCloud user. Set execute=true to reset; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("reset_password", "user", args.Identifier, id, nil)
			}
			_, err = client.Post(ctx, "/systemusers/"+id+"/expire", nil)
			if err != nil {
				return errorResult(fmt.Sprintf("resetting password: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Password reset email sent to user %s.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "users_search", "Search for JumpCloud users by keyword across username, email, firstname, lastname. This is a narrower projection than fetching one user by id, not the same object: it omits fields a single-user fetch returns (recoveryEmail, admin among them), and it omits `admin` entirely for a non-admin where that fetch returns an empty object — so testing key presence gives a different answer per tool. Read admin.id / admin.roleName rather than checking whether the key exists, and fetch the single user by id when you need the complete object. Field sets also vary BETWEEN RECORDS of one response, since the API omits empty values per record: one user may carry public_key while the next does not. Do not infer a schema from the first record.",
		func(ctx context.Context, req *mcp.CallToolRequest, args searchInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			body := map[string]any{"searchTerm": map[string]string{"op": "or", "searchTerm": args.Term}}
			result, err := client.Search(ctx, "/search/systemusers", body, api.SearchOptions{Limit: args.Limit, Sort: args.Sort})
			if err != nil {
				return errorResult(fmt.Sprintf("searching users: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "users_ssh_keys_list", "List a JumpCloud user's SSH public keys — the keys granting them key-based login on the Linux devices they are bound to.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/systemusers/"+id+"/sshkeys", api.ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing SSH keys: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "users_ssh_keys_add", "Add an SSH public key to a JumpCloud user — grants them key-based login on every Linux device they are bound to. Note this GRANTS ACCESS. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args sshKeyAddInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.User, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{
				"name":       args.Name,
				"public_key": args.PublicKey,
			}
			if !args.Execute {
				return planResult("add", "SSH key", args.Name, id, body)
			}
			data, err := client.Create(ctx, "/systemusers/"+id+"/sshkeys", body)
			if err != nil {
				return errorResult(fmt.Sprintf("adding SSH key: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "users_ssh_keys_delete", "Delete an SSH key from a JumpCloud user. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args sshKeyDeleteInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.User, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "SSH key", args.KeyID, args.KeyID, map[string]string{"user": args.User})
			}
			_, err = client.Delete(ctx, "/systemusers/"+id+"/sshkeys/"+args.KeyID)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting SSH key: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("SSH key %q deleted successfully", args.KeyID)), nil, nil
		},
	)
}

func (s *Server) registerDeviceTools() {
	addTypedTool(s, "devices_list", "List the JumpCloud device fleet — every machine, computer, laptop, desktop or server (JumpCloud calls them systems) enrolled in the org. Use this for inventory, fleet-wide reporting, or finding a machine when you do not know its hostname. Returns full device objects including displayName, hostname, os, osVersion, serialNumber, lastContact and agentVersion.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/systems", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing devices: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "devices_get", "Get a single JumpCloud device by hostname or ID. Returns the full device object. NOTE on userMetrics: this endpoint returns the SHORT form — 5 keys per record (userName, admin, managed, suspended, secureTokenEnabled). lastLogin and lastPasswordChange are ABSENT here and present when the same device is returned by a keyword search, which returns 13 keys for the same field on the same device. Reading userMetrics[0].lastLogin here yields undefined, not an error, so use a keyword search when you need login or password timestamps. Both shapes come from JumpCloud; jc passes each through unchanged rather than inventing the missing keys.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.DeviceConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/systems/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting device: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "devices_lock", "Send MDM lock command to a device. Set execute=true to lock; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			return s.runDeviceMDMTool(ctx, args, "lock")
		},
	)

	addTypedTool(s, "devices_restart", "Send MDM restart command to a device. Set execute=true to restart; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			return s.runDeviceMDMTool(ctx, args, "restart")
		},
	)

	addTypedTool(s, "devices_erase", "Send MDM erase (wipe) command to a device. THIS IS EXTREMELY DESTRUCTIVE — it will wipe all data. Set execute=true to erase; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			return s.runDeviceMDMTool(ctx, args, "erase")
		},
	)

	addTypedTool(s, "devices_update", "Change an enrolled JumpCloud device (system) — rename it, set its display name, adjust its settings. Only the fields you pass are changed. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args deviceUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{}
			if args.DisplayName != "" {
				body["displayName"] = args.DisplayName
			}
			if args.AllowSshPasswordAuthentication != nil {
				body["allowSshPasswordAuthentication"] = *args.AllowSshPasswordAuthentication
			}
			if args.AllowSshRootLogin != nil {
				body["allowSshRootLogin"] = *args.AllowSshRootLogin
			}
			if args.AllowMultiFactorAuthentication != nil {
				body["allowMultiFactorAuthentication"] = *args.AllowMultiFactorAuthentication
			}
			if args.AllowPublicKeyAuthentication != nil {
				body["allowPublicKeyAuthentication"] = *args.AllowPublicKeyAuthentication
			}
			if len(body) == 0 {
				return errorResult("no fields to update — provide at least one field"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.DeviceConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("update", "device", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/systems/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating device: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "devices_delete", "Remove a device (system) from JumpCloud — decommission, retire, unenroll or wipe a machine from the directory. This is DESTRUCTIVE: the device record and its bindings are removed, and the agent stops being managed. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.DeviceConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "device", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/systems/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting device: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Device %s deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "devices_search", "Search for JumpCloud devices by keyword across hostname, displayName, os, serialNumber. NOTE on userMetrics: this endpoint returns the LONG form — 13 keys per record, a superset of what a single-device fetch returns, adding lastLogin, lastPasswordChange, isFDEUser, userNameHash, collectionTime, creationTime, secureTokenPwEnteredTime and userPasswordSavedSakTime. fetching one device by id returns only 5 for the same field on the same device, so code written against one shape breaks silently against the other. Field sets vary BETWEEN RECORDS of one response: one device may carry domainInfo.domainSid and lack mdm.internal while the next is the reverse, and primarySystemUser is an object on one record and null on another. Do not infer a schema from the first record.",
		func(ctx context.Context, req *mcp.CallToolRequest, args searchInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			body := map[string]any{"searchTerm": map[string]string{"op": "or", "searchTerm": args.Term}}
			result, err := client.Search(ctx, "/search/systems", body, api.SearchOptions{Limit: args.Limit, Sort: args.Sort})
			if err != nil {
				return errorResult(fmt.Sprintf("searching devices: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "devices_fde_key", "Retrieve the Full Disk Encryption recovery key for a device.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			v1Client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V1 client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, v1Client, args.Identifier, resolve.DeviceConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			v2Client, v2Err := newV2ClientFunc()
			if v2Err != nil {
				return errorResult(fmt.Sprintf("creating V2 client: %v", v2Err)), nil, nil
			}
			data, err := v2Client.Get(ctx, "/systems/"+id+"/fdekey")
			if err != nil {
				return errorResult(fmt.Sprintf("getting FDE key: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)
}

func (s *Server) runDeviceMDMTool(ctx context.Context, args destructiveInput, action string) (*mcp.CallToolResult, any, error) {
	if s.readOnly {
		return errorResult("server is in read-only mode"), nil, nil
	}
	client, err := newV1ClientFunc()
	if err != nil {
		return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
	}
	id, err := resolveV1(ctx, client, args.Identifier, resolve.DeviceConfig)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	if !args.Execute {
		return planResult(action, "device", args.Identifier, id, nil)
	}
	_, err = client.Post(ctx, "/systems/"+id+"/command/builtin/"+action, nil)
	if err != nil {
		return errorResult(fmt.Sprintf("%s device: %v", action, err)), nil, nil
	}
	return textResult(fmt.Sprintf("Device %s %s command sent successfully.", args.Identifier, action)), nil, nil
}

func (s *Server) registerGroupTools() {
	addTypedTool(s, "groups_list", "List all JumpCloud user groups and device (system) groups. Returns group objects with id, name, type.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			userGroups, err := client.ListAll(ctx, "/usergroups", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing user groups: %v", err)), nil, nil
			}
			deviceGroups, err := client.ListAll(ctx, "/systemgroups", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing device groups: %v", err)), nil, nil
			}
			all := append(userGroups.Data, deviceGroups.Data...)
			return rawListPage(all)
		},
	)

	addTypedTool(s, "groups_add_member", "Add a user or device to a group. Set execute=true to add; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args membershipInput) (*mcp.CallToolResult, any, error) {
			return s.runMembershipTool(ctx, args, "add")
		},
	)

	addTypedTool(s, "groups_remove_member", "Remove a user or device FROM A GROUP — revoke someone's access to one group. Revokes what that group grants, and nothing else. The member itself is untouched: it keeps existing, keeps its other groups, and can still sign in. Group membership only; the account is not affected. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args membershipInput) (*mcp.CallToolResult, any, error) {
			return s.runMembershipTool(ctx, args, "remove")
		},
	)

	// --- User group CRUD ---

	addTypedTool(s, "groups_user_list", "List all JumpCloud user groups. Returns group objects with id, name, description. Envelope: `returned` is how many are in this response; `total` is how many exist and is ABSENT when the API does not report one — do not read a missing total as zero, and do not page against `returned`.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/usergroups", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing user groups: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "groups_user_get", "Get a single JumpCloud user group by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.UserGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/usergroups/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting user group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "groups_user_create", "Create a user group — a collection of people used to grant application access, assign policies, or scope permissions. Distinct from a DEVICE group, which collects machines rather than people. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args groupCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name": args.Name,
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "user group", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/usergroups", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating user group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "groups_user_update", "Update a JumpCloud user group. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args groupUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.UserGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			if !args.Execute {
				return planResult("update", "user group", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/usergroups/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating user group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "groups_user_delete", "Delete a JumpCloud user group. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.UserGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "user group", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/usergroups/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting user group: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("User group %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	// --- Device group CRUD ---

	addTypedTool(s, "groups_device_list", "List all JumpCloud device (system) groups. Returns group objects with id, name, description. Envelope: `returned` is how many are in this response; `total` is how many exist and is ABSENT when the API does not report one — do not read a missing total as zero, and do not page against `returned`.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/systemgroups", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing device groups: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "groups_device_get", "Get a single JumpCloud device (system) group by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.DeviceGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/systemgroups/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting device group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "groups_device_create", "Create a device group (JumpCloud calls it a system group) — a collection of machines, computers or laptops used to target policies, commands and software. Distinct from a USER group, which collects people rather than machines.",
		func(ctx context.Context, req *mcp.CallToolRequest, args groupCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name": args.Name,
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, "/systemgroups", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating device group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "groups_device_update", "Update a JumpCloud device (system) group. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args groupUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.DeviceGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			if !args.Execute {
				return planResult("update", "device group", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/systemgroups/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating device group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "groups_device_delete", "Delete a device group (system group) — the group of machines itself, not the devices in it. Members are unaffected and stay enrolled. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.DeviceGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "device group", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/systemgroups/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting device group: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Device group %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) runMembershipTool(ctx context.Context, args membershipInput, op string) (*mcp.CallToolResult, any, error) {
	if s.readOnly {
		return errorResult("server is in read-only mode"), nil, nil
	}
	memberType := strings.ToLower(args.MemberType)
	if memberType != "user" && memberType != "device" {
		return errorResult("member_type must be 'user' or 'device'"), nil, nil
	}

	v2Client, err := newV2ClientFunc()
	if err != nil {
		return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
	}

	// Resolve group.
	var groupID string
	var groupEndpoint, memberEndpoint string
	var v2Resolver = resolve.NewV2Resolver(v2Client)
	if memberType == "user" {
		groupID, err = v2Resolver.Resolve(ctx, args.Group, resolve.UserGroupConfig)
		if err != nil {
			return errorResult(fmt.Sprintf("resolving group: %v", err)), nil, nil
		}
		groupEndpoint = "/usergroups"
		memberEndpoint = "/usergroups/" + groupID + "/members"
	} else {
		groupID, err = v2Resolver.Resolve(ctx, args.Group, resolve.DeviceGroupConfig)
		if err != nil {
			return errorResult(fmt.Sprintf("resolving group: %v", err)), nil, nil
		}
		groupEndpoint = "/systemgroups"
		memberEndpoint = "/systemgroups/" + groupID + "/membership"
	}
	_ = groupEndpoint

	// Resolve member.
	v1Client, err := newV1ClientFunc()
	if err != nil {
		return errorResult(fmt.Sprintf("creating V1 client: %v", err)), nil, nil
	}
	var memberID string
	if memberType == "user" {
		memberID, err = resolveV1(ctx, v1Client, args.Member, resolve.UserConfig)
	} else {
		memberID, err = resolveV1(ctx, v1Client, args.Member, resolve.DeviceConfig)
	}
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}

	if !args.Execute {
		effects := map[string]string{
			"operation":   op,
			"group":       args.Group,
			"group_id":    groupID,
			"member":      args.Member,
			"member_id":   memberID,
			"member_type": memberType,
		}
		return planResult(op+"_member", "group_membership", args.Group, groupID, effects)
	}

	apiType := memberType
	if memberType == "device" {
		apiType = "system"
	}
	body := map[string]string{
		"op":   op,
		"type": apiType,
		"id":   memberID,
	}
	_, err = v2Client.Create(ctx, memberEndpoint, body)
	if err != nil {
		return errorResult(fmt.Sprintf("%s member: %v", op, err)), nil, nil
	}
	verb := "added to"
	if op == "remove" {
		verb = "removed from"
	}
	return textResult(fmt.Sprintf("Member %s %s group %s.", args.Member, verb, args.Group)), nil, nil
}

func (s *Server) registerInsightsTools() {
	addTypedTool(s, "insights_query", "Query JumpCloud Directory Insights events. Returns audit/activity events matching the criteria.",
		func(ctx context.Context, req *mcp.CallToolRequest, args insightsQueryInput) (*mcp.CallToolResult, any, error) {
			client, err := newInsightsClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating Insights client: %v", err)), nil, nil
			}
			if err := api.ValidateService(args.Service); err != nil {
				return errorResult(err.Error()), nil, nil
			}
			startTime, endTime, err := resolveTimeRange(args.Last, args.Start, args.End)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			query := api.InsightsQuery{
				Service:   args.Service,
				StartTime: startTime,
				EndTime:   endTime,
			}
			if args.EventType != "" {
				query.SearchTermFilter = map[string]any{"event_type": args.EventType}
			}
			result, err := client.QueryEvents(ctx, query, api.InsightsQueryOptions{
				Limit: args.Limit,
			})
			if err != nil {
				return errorResult(fmt.Sprintf("querying events: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "insights_count", "Count JumpCloud Directory Insights events matching criteria. Returns a single count number.",
		func(ctx context.Context, req *mcp.CallToolRequest, args insightsCountInput) (*mcp.CallToolResult, any, error) {
			client, err := newInsightsClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating Insights client: %v", err)), nil, nil
			}
			if err := api.ValidateService(args.Service); err != nil {
				return errorResult(err.Error()), nil, nil
			}
			startTime, endTime, err := resolveTimeRange(args.Last, args.Start, args.End)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			query := api.InsightsQuery{
				Service:   args.Service,
				StartTime: startTime,
				EndTime:   endTime,
			}
			if args.EventType != "" {
				query.SearchTermFilter = map[string]any{"event_type": args.EventType}
			}
			count, err := client.CountEvents(ctx, query)
			if err != nil {
				return errorResult(fmt.Sprintf("counting events: %v", err)), nil, nil
			}
			res, err := jsonResult(map[string]int{"count": count})
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return res, nil, nil
		},
	)

	addTypedTool(s, "insights_distinct", "Get distinct values for a field from JumpCloud Directory Insights events.",
		func(ctx context.Context, req *mcp.CallToolRequest, args insightsDistinctInput) (*mcp.CallToolResult, any, error) {
			client, err := newInsightsClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating Insights client: %v", err)), nil, nil
			}
			if err := api.ValidateService(args.Service); err != nil {
				return errorResult(err.Error()), nil, nil
			}
			startTime, endTime, err := resolveTimeRange(args.Last, args.Start, args.End)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			query := api.InsightsQuery{
				Service:   args.Service,
				StartTime: startTime,
				EndTime:   endTime,
			}
			if args.EventType != "" {
				query.SearchTermFilter = map[string]any{"event_type": args.EventType}
			}
			data, err := client.DistinctEvents(ctx, query, args.Field)
			if err != nil {
				return errorResult(fmt.Sprintf("querying distinct values: %v", err)), nil, nil
			}
			return rawListPage(data)
		},
	)
}

func (s *Server) registerCommandTools() {
	addTypedTool(s, "commands_list", "List all JumpCloud commands. Returns command objects with name, commandType, command, schedule fields.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/commands", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing commands: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "commands_run", "Trigger a JumpCloud command on a device or device group. Set execute=true to run; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args commandRunInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			// Resolve command.
			cmdResolver := resolve.NewResolver(client)
			cmdID, err := cmdResolver.Resolve(ctx, args.Command, resolve.CommandConfig)
			if err != nil {
				return errorResult(fmt.Sprintf("resolving command: %v", err)), nil, nil
			}
			// Determine if target is a device or device group.
			targetID := args.Target
			isDeviceID := resolve.IsID(args.Target)
			if !isDeviceID {
				// Try resolving as device first.
				deviceResolver := resolve.NewResolver(client)
				id, deviceErr := deviceResolver.Resolve(ctx, args.Target, resolve.DeviceConfig)
				if deviceErr == nil {
					targetID = id
					isDeviceID = true
				}
			}

			if !args.Execute {
				effects := map[string]string{
					"command":    args.Command,
					"command_id": cmdID,
					"target":     args.Target,
					"target_id":  targetID,
				}
				return planResult("run", "command", args.Command, cmdID, effects)
			}

			// The command id MUST go under "_id" — /runcommand 400s with
			// "command id is required" for any other field name (KLA-484).
			var systemIDs, systemGroupIDs []string
			if isDeviceID {
				systemIDs = []string{targetID}
			} else {
				systemGroupIDs = []string{targetID}
			}
			body := command.RunBody(cmdID, systemIDs, systemGroupIDs)
			_, err = client.Post(ctx, "/runcommand", body)
			if err != nil {
				return errorResult(fmt.Sprintf("running command: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Command %s triggered on %s.", args.Command, args.Target)), nil, nil
		},
	)

	addTypedTool(s, "commands_get", "Get a single JumpCloud command by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.CommandConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/commands/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting command: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "commands_create", "Create a JumpCloud command — a script (bash, PowerShell, Windows batch) that can be run on enrolled devices, on a schedule or on demand. Creating it does not run it — running is a separate operation.",
		func(ctx context.Context, req *mcp.CallToolRequest, args commandCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			commandType := strings.ToLower(strings.TrimSpace(args.CommandType))
			shell := strings.ToLower(strings.TrimSpace(args.Shell))
			if err := command.ValidateShell(shell); err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{
				"name":        args.Name,
				"command":     args.Command,
				"commandType": commandType,
			}
			switch commandType {
			case "windows":
				if shell == "" {
					shell = command.DefaultWindowsShell
				}
				body["shell"] = shell
			default:
				if shell != "" {
					return errorResult(fmt.Sprintf("shell only applies to windows commands (got command_type %q)", commandType)), nil, nil
				}
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "command", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/commands", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating command: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "commands_update", "Update an existing JumpCloud command. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args commandUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.CommandConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}

			// Read-modify-write: PUT /commands/{id} is a full-object
			// replace, so fetch the current object and merge changes onto
			// it. A sparse body would revert unspecified fields to their
			// server defaults (notably commandType → "linux") — KLA-484.
			current, err := client.Get(ctx, "/commands/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("fetching command: %v", err)), nil, nil
			}
			var obj map[string]any
			if err := json.Unmarshal(current, &obj); err != nil {
				return errorResult(fmt.Sprintf("parsing current command: %v", err)), nil, nil
			}

			changes := map[string]string{}
			if args.Name != "" {
				obj["name"] = args.Name
				changes["name"] = args.Name
			}
			if args.Command != "" {
				obj["command"] = args.Command
				changes["command"] = args.Command
			}
			if args.CommandType != "" {
				ct := strings.ToLower(strings.TrimSpace(args.CommandType))
				obj["commandType"] = ct
				changes["commandType"] = ct
			}
			if args.Shell != "" {
				sh := strings.ToLower(strings.TrimSpace(args.Shell))
				if err := command.ValidateShell(sh); err != nil {
					return errorResult(err.Error()), nil, nil
				}
				obj["shell"] = sh
				changes["shell"] = sh
			}
			if len(changes) == 0 {
				return errorResult("no fields to update — provide at least one field (name, command, command_type, shell)"), nil, nil
			}

			// Reconcile shell with the merged command type.
			switch mergedType, _ := obj["commandType"].(string); mergedType {
			case "windows":
				// A Windows command with an empty shell won't run, so
				// default it — covers converting a command to windows via
				// command_type without a shell (same guard as create).
				// Record it in changes too so the execute=false plan
				// preview reflects the shell the execute path will persist.
				if sh, _ := obj["shell"].(string); sh == "" {
					obj["shell"] = command.DefaultWindowsShell
					changes["shell"] = command.DefaultWindowsShell
				}
			default:
				if args.Shell != "" {
					return errorResult(fmt.Sprintf("shell only applies to windows commands (this command is %q)", mergedType)), nil, nil
				}
				delete(obj, "shell")
			}

			if !args.Execute {
				return planResult("update", "command", args.Identifier, id, changes)
			}

			command.StripServerManaged(obj)
			data, err := client.Update(ctx, "/commands/"+id, obj)
			if err != nil {
				return errorResult(fmt.Sprintf("updating command: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "commands_delete", "Permanently delete a JumpCloud command. Set execute=true to delete; otherwise returns a plan. IRREVERSIBLE.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.CommandConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "command", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/commands/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting command: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Command %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "commands_results", "List execution results for one JumpCloud command: device, exit code, stdout, stderr. "+
		"Newest first, 10 by default, at most 50. Long stdout, stderr and script body are cut to their start and end "+
		"so the response fits (stdoutTruncated, stdoutBytes say so); `jc commands results` shows them in full.",
		func(ctx context.Context, req *mcp.CallToolRequest, args commandResultsInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			limit := args.Limit
			if limit == 0 {
				limit = commandResultsDefaultLimit
			}
			if limit < 0 || limit > commandResultsMaxLimit {
				return errorResult(fmt.Sprintf("limit must be between 1 and %d, got %d", commandResultsMaxLimit, limit)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.CommandConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			results, err := command.ListResults(ctx, client, id, command.ResultsOptions{Limit: limit, Sort: args.Sort})
			if err != nil {
				return errorResult(fmt.Sprintf("listing command results: %v", err)), nil, nil
			}
			res, err := jsonResult(commandResultsResult(results))
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return res, nil, nil
		},
	)

	addTypedTool(s, "commands_trigger", "Fire a command trigger by name. Triggers run pre-configured commands without needing a command ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args commandTriggerInput) (*mcp.CallToolResult, any, error) {
			// Read-only mode hides this tool (readonly_tools.go); this is the
			// second line of defence. Before JCCLI-15 it had no read-only
			// check, so --read-only did not stop a trigger from running
			// commands on devices.
			if res := s.refuseReadOnly("commands_trigger", args.Execute); res != nil {
				return res, nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			var body any
			if args.Data != "" {
				var parsed map[string]any
				if err := json.Unmarshal([]byte(args.Data), &parsed); err != nil {
					return errorResult(fmt.Sprintf("invalid data JSON: %v", err)), nil, nil
				}
				body = parsed
			}
			if !args.Execute {
				return planResult("fire", "command trigger", args.TriggerName, "", body)
			}
			result, err := client.Post(ctx, "/command/trigger/"+args.TriggerName, body)
			if err != nil {
				return errorResult(fmt.Sprintf("triggering command: %v", err)), nil, nil
			}
			return textResult(string(result)), nil, nil
		},
	)
}

func (s *Server) registerPolicyTools() {
	addTypedTool(s, "policies_list", "List all JumpCloud policies. Returns policy objects with id, name, template, os fields. Envelope: `returned` is how many are in this response; `total` is how many exist and is ABSENT when the API does not report one — do not read a missing total as zero, and do not page against `returned`.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/policies", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing policies: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "policies_get", "Get one JumpCloud policy by name or ID — a device configuration setting (screen lock, FileVault, firewall, password rules) applied to Macs, Windows or Linux machines.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/policies/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "policies_create", "Create a new JumpCloud policy from a template.",
		func(ctx context.Context, req *mcp.CallToolRequest, args policyCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name":     args.Name,
				"template": map[string]string{"id": args.TemplateID},
			}
			if args.Values != "" {
				var values any
				if err := json.Unmarshal([]byte(args.Values), &values); err != nil {
					return errorResult(fmt.Sprintf("invalid values JSON: %v", err)), nil, nil
				}
				body["values"] = values
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "policy", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/policies", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "policies_update", "Update an existing JumpCloud policy. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args policyUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.Values != "" {
				var values any
				if err := json.Unmarshal([]byte(args.Values), &values); err != nil {
					return errorResult(fmt.Sprintf("invalid values JSON: %v", err)), nil, nil
				}
				body["values"] = values
			}
			if !args.Execute {
				return planResult("update", "policy", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/policies/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "policies_delete", "Permanently delete a JumpCloud policy. Set execute=true to delete; otherwise returns a plan. IRREVERSIBLE.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "policy", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/policies/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting policy: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Policy %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "policies_results", "List policy application results per device for a JumpCloud policy.",
		func(ctx context.Context, req *mcp.CallToolRequest, args resultsInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts := api.V2ListOptions{
				Limit: args.Limit,
				Sort:  args.Sort,
			}
			result, err := client.ListAll(ctx, "/policies/"+id+"/policystatuses", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing policy results: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)
}

func (s *Server) registerAuthPolicyTools() {
	addTypedTool(s, "auth_policies_list", "List all JumpCloud authentication policies for conditional access. Returns policy objects with id, name, disabled, type, conditions, effect fields.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/authn/policies", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing auth policies: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "auth_policies_get", "Get a single JumpCloud authentication policy by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/authn/policies/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting auth policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "auth_policies_create", "Create a new JumpCloud authentication policy. Conditions are specified as a raw JSON string.",
		func(ctx context.Context, req *mcp.CallToolRequest, args authPolicyCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name":     args.Name,
				"disabled": args.Disabled,
			}
			if args.Type != "" {
				body["type"] = args.Type
			}
			if args.Conditions != "" {
				var cond any
				if err := json.Unmarshal([]byte(args.Conditions), &cond); err != nil {
					return errorResult(fmt.Sprintf("invalid conditions JSON: %v", err)), nil, nil
				}
				body["conditions"] = cond
			}
			if args.MFA {
				body["mfa"] = map[string]any{"required": true}
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "authentication policy", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/authn/policies", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating auth policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "auth_policies_update", "Update a JumpCloud authentication policy. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args authPolicyUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.Conditions != "" {
				var cond any
				if err := json.Unmarshal([]byte(args.Conditions), &cond); err != nil {
					return errorResult(fmt.Sprintf("invalid conditions JSON: %v", err)), nil, nil
				}
				body["conditions"] = cond
			}
			if args.Disabled != nil {
				body["disabled"] = *args.Disabled
			}
			if !args.Execute {
				return planResult("update", "auth policy", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/authn/policies/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating auth policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "auth_policies_delete", "Delete an authentication policy permanently — the rule is destroyed and cannot be switched back on. Irreversible. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "auth policy", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/authn/policies/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting auth policy: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Auth policy %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "auth_policies_simulate", "Simulate whether a user would be allowed or denied by an authentication policy. Evaluates policy conditions locally against the provided context.",
		func(ctx context.Context, req *mcp.CallToolRequest, args simulateInput) (*mcp.CallToolResult, any, error) {
			v2Client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
			}
			v1Client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V1 client: %v", err)), nil, nil
			}

			// Resolve policy.
			r := resolve.NewV2Resolver(v2Client)
			policyID, err := r.Resolve(ctx, args.Policy, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			policyRaw, err := v2Client.Get(ctx, "/authn/policies/"+policyID)
			if err != nil {
				return errorResult(fmt.Sprintf("getting policy: %v", err)), nil, nil
			}

			var policy simulator.Policy
			if err := json.Unmarshal(policyRaw, &policy); err != nil {
				return errorResult(fmt.Sprintf("parsing policy: %v", err)), nil, nil
			}

			// Resolve user.
			userID, err := resolveV1(ctx, v1Client, args.User, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}

			// Fetch user's group memberships.
			memberResult, _ := v2Client.ListAll(ctx, "/users/"+userID+"/memberof", api.V2ListOptions{})
			var userGroups []string
			if memberResult != nil {
				for _, raw := range memberResult.Data {
					var assoc struct {
						ID   string `json:"id"`
						Type string `json:"type"`
					}
					if err := json.Unmarshal(raw, &assoc); err == nil && assoc.Type == "user_group" {
						userGroups = append(userGroups, assoc.ID)
					}
				}
			}

			simCtx := simulator.SimulationContext{
				UserID:     userID,
				UserGroups: userGroups,
				IP:         args.IP,
				Location:   args.Location,
			}

			// IP resolver.
			ipResolver := func(listID string) ([]string, error) {
				raw, err := v2Client.Get(ctx, "/iplists/"+listID)
				if err != nil {
					return nil, err
				}
				var ipList struct {
					IPs []string `json:"ips"`
				}
				if err := json.Unmarshal(raw, &ipList); err != nil {
					return nil, err
				}
				return ipList.IPs, nil
			}

			result := simulator.EvaluatePolicy(policy, simCtx, ipResolver)
			res, err := jsonResult(result)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return res, nil, nil
		},
	)

	addTypedTool(s, "auth_policies_blast_radius", "Analyze which users are affected by an authentication policy. Returns the list of users in the policy's target groups.",
		func(ctx context.Context, req *mcp.CallToolRequest, args blastRadiusInput) (*mcp.CallToolResult, any, error) {
			v2Client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(v2Client)
			policyID, err := r.Resolve(ctx, args.Policy, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			policyRaw, err := v2Client.Get(ctx, "/authn/policies/"+policyID)
			if err != nil {
				return errorResult(fmt.Sprintf("getting policy: %v", err)), nil, nil
			}

			var policy struct {
				Name    string `json:"name"`
				Targets struct {
					UserGroups []string `json:"userGroups"`
					AllUsers   bool     `json:"allUsers"`
				} `json:"targets"`
			}
			if err := json.Unmarshal(policyRaw, &policy); err != nil {
				return errorResult(fmt.Sprintf("parsing policy: %v", err)), nil, nil
			}

			limit := args.Limit
			if limit == 0 {
				limit = 100
			}

			if policy.Targets.AllUsers {
				res, err := jsonResult(map[string]any{
					"all_users": true,
					"message":   fmt.Sprintf("Policy %q targets ALL users.", policy.Name),
				})
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				return res, nil, nil
			}

			if len(policy.Targets.UserGroups) == 0 {
				res, err := jsonResult(map[string]any{
					"groups":  0,
					"members": 0,
					"message": fmt.Sprintf("Policy %q has no target user groups.", policy.Name),
				})
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				return res, nil, nil
			}

			seen := make(map[string]bool)
			var members []json.RawMessage
			for _, groupID := range policy.Targets.UserGroups {
				if len(members) >= limit {
					break
				}
				result, err := v2Client.ListAll(ctx, "/usergroups/"+groupID+"/members", api.V2ListOptions{})
				if err != nil {
					continue
				}
				for _, raw := range result.Data {
					var m struct {
						ID string `json:"id"`
					}
					if err := json.Unmarshal(raw, &m); err == nil && !seen[m.ID] {
						seen[m.ID] = true
						members = append(members, raw)
						if len(members) >= limit {
							break
						}
					}
				}
			}

			return rawListPage(members)
		},
	)

	addTypedTool(s, "auth_policies_enable", "Enable a disabled JumpCloud authentication policy. Set execute=true to enable; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("enable", "auth policy", args.Identifier, id, nil)
			}
			data, err := client.Update(ctx, "/authn/policies/"+id, map[string]any{"disabled": false})
			if err != nil {
				return errorResult(fmt.Sprintf("enabling auth policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "auth_policies_disable", "Turn an authentication policy off while keeping it — it stops applying but survives and can be switched back on later. Reversible. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AuthPolicyConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("disable", "auth policy", args.Identifier, id, nil)
			}
			data, err := client.Update(ctx, "/authn/policies/"+id, map[string]any{"disabled": true})
			if err != nil {
				return errorResult(fmt.Sprintf("disabling auth policy: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)
}

func (s *Server) registerIPListTools() {
	addTypedTool(s, "iplists_list", "List all JumpCloud IP lists. Returns objects with id, name, description.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/iplists", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing IP lists: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "iplists_get", "Get a single JumpCloud IP list by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.IPListConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/iplists/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting IP list: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "iplists_create", "Create a new JumpCloud IP list. IPs can be single addresses, CIDR ranges, or IP ranges.",
		func(ctx context.Context, req *mcp.CallToolRequest, args ipListCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name": args.Name,
				"ips":  args.IPs,
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "IP list", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/iplists", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating IP list: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "iplists_update", "Update a JumpCloud IP list. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args ipListUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.IPListConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			if len(args.IPs) > 0 {
				body["ips"] = args.IPs
			}
			if !args.Execute {
				return planResult("update", "IP list", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/iplists/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating IP list: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "iplists_delete", "Delete a JumpCloud IP list. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.IPListConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "IP list", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/iplists/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting IP list: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("IP list %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerIdentityProviderTools() {
	addTypedTool(s, "identity_providers_list", "List all JumpCloud identity providers. Returns objects with id, name, type, clientId, url.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "identityProviders"
			result, err := client.ListAll(ctx, "/identity-providers", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing identity providers: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "identity_providers_get", "Get a single JumpCloud identity provider by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.IdentityProviderConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/identity-providers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting identity provider: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "identity_providers_create", "Create a new JumpCloud identity provider. Types: OIDC, GOOGLE, OKTA, AZURE.",
		func(ctx context.Context, req *mcp.CallToolRequest, args identityProviderCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name": args.Name,
				"type": args.Type,
				"oidc": map[string]any{
					"clientId":     args.ClientID,
					"clientSecret": args.ClientSecret,
					"url":          args.URL,
				},
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "identity provider", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/identity-providers", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating identity provider: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "identity_providers_update", "Update a JumpCloud identity provider. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args identityProviderUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.IdentityProviderConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			// Fetch current to merge (PUT requires full object).
			current, err := client.Get(ctx, "/identity-providers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting identity provider: %v", err)), nil, nil
			}
			var obj map[string]any
			json.Unmarshal(current, &obj)
			if args.Name != "" {
				obj["name"] = args.Name
			}
			if args.Type != "" {
				obj["type"] = args.Type
			}
			oidc, _ := obj["oidc"].(map[string]any)
			if oidc == nil {
				oidc = map[string]any{}
			}
			if args.ClientID != "" {
				oidc["clientId"] = args.ClientID
			}
			if args.ClientSecret != "" {
				oidc["clientSecret"] = args.ClientSecret
			}
			if args.URL != "" {
				oidc["url"] = args.URL
			}
			obj["oidc"] = oidc
			if !args.Execute {
				return planResult("update", "identity provider", args.Identifier, id, obj)
			}
			data, err := client.Update(ctx, "/identity-providers/"+id, obj)
			if err != nil {
				return errorResult(fmt.Sprintf("updating identity provider: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "identity_providers_delete", "Delete a JumpCloud identity provider. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.IdentityProviderConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "identity provider", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/identity-providers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting identity provider: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Identity provider %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerSoftwareTools() {
	addTypedTool(s, "software_list", "List all JumpCloud software apps. Returns objects with id, displayName, settings, createdAt, updatedAt.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/softwareapps", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing software apps: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "software_get", "Get a single JumpCloud software app by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SoftwareAppConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/softwareapps/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting software app: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "software_create", "Create a new JumpCloud software app. Settings is a raw JSON array of package configurations.",
		func(ctx context.Context, req *mcp.CallToolRequest, args softwareCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"displayName": args.Name,
			}
			if args.Settings != "" {
				var settings any
				if err := json.Unmarshal([]byte(args.Settings), &settings); err != nil {
					return errorResult(fmt.Sprintf("invalid settings JSON: %v", err)), nil, nil
				}
				body["settings"] = settings
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "software app", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/softwareapps", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating software app: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "software_update", "Update a JumpCloud software app. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args softwareUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SoftwareAppConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["displayName"] = args.Name
			}
			if args.Settings != "" {
				var settings any
				if err := json.Unmarshal([]byte(args.Settings), &settings); err != nil {
					return errorResult(fmt.Sprintf("invalid settings JSON: %v", err)), nil, nil
				}
				body["settings"] = settings
			}
			if !args.Execute {
				return planResult("update", "software app", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/softwareapps/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating software app: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "software_delete", "Delete a JumpCloud software app. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SoftwareAppConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "software app", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/softwareapps/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting software app: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Software app %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "software_statuses", "List deployment statuses for a JumpCloud software app. Shows per-device installation status.",
		func(ctx context.Context, req *mcp.CallToolRequest, args softwareStatusesInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SoftwareAppConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/softwareapps/"+id+"/statuses", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing software statuses: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "software_associations", "List device associations for a JumpCloud software app.",
		func(ctx context.Context, req *mcp.CallToolRequest, args softwareStatusesInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SoftwareAppConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/softwareapps/"+id+"/associations?targets=system", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing software associations: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "software_reclaim_license", "Reclaim a software license from a device. Set execute=true to reclaim; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args softwareReclaimInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			v2, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(v2)
			appID, err := r.Resolve(ctx, args.Identifier, resolve.SoftwareAppConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("reclaim-license", "software app", args.Identifier, appID, map[string]any{"device": args.DeviceID})
			}
			body := map[string]any{"device_id": args.DeviceID}
			_, err = v2.Create(ctx, "/softwareapps/"+appID+"/reclaim-licenses", body)
			if err != nil {
				return errorResult(fmt.Sprintf("reclaiming license: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("License reclaimed from device %q for software app %q.", args.DeviceID, args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerAssetsTools() {
	s.registerAssetSubTools("devices", "/assets/devices", "device asset", resolve.DeviceAssetConfig)
	s.registerAssetSubTools("accessories", "/assets/accessories", "accessory asset", resolve.AccessoryAssetConfig)
	s.registerAssetSubTools("locations", "/assets/locations", "location asset", resolve.LocationAssetConfig)
}

func (s *Server) registerAssetSubTools(subName, endpoint, noun string, cfg resolve.ResourceConfig) {
	prefix := "assets_" + subName

	addTypedTool(s, prefix+"_list", fmt.Sprintf("List all JumpCloud %ss. Returns flattened objects from the asset fields structure.", noun),
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, endpoint, opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing %ss: %v", noun, err)), nil, nil
			}
			flattened := mcpFlattenAssetFields(result.Data)
			return rawListPage(flattened)
		},
	)

	addTypedTool(s, prefix+"_get", fmt.Sprintf("Get a single JumpCloud %s by name or ID.", noun),
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, cfg)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, endpoint+"/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting %s: %v", noun, err)), nil, nil
			}
			flattened := mcpFlattenAssetFields([]json.RawMessage{data})
			if len(flattened) > 0 {
				return textResult(string(flattened[0])), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, prefix+"_create", fmt.Sprintf("Create a new JumpCloud %s. Fields are key-value pairs (e.g. Name, Serial Number, Status).", noun),
		func(ctx context.Context, req *mcp.CallToolRequest, args assetCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			if len(args.Fields) == 0 {
				return errorResult("at least one field is required"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, endpoint, map[string]any{"fields": args.Fields})
			if err != nil {
				return errorResult(fmt.Sprintf("creating %s: %v", noun, err)), nil, nil
			}
			flattened := mcpFlattenAssetFields([]json.RawMessage{data})
			if len(flattened) > 0 {
				return textResult(string(flattened[0])), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, prefix+"_update", fmt.Sprintf("Update a JumpCloud %s. Set execute=true to apply; otherwise returns a plan.", noun),
		func(ctx context.Context, req *mcp.CallToolRequest, args assetUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			if len(args.Fields) == 0 {
				return errorResult("at least one field is required"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, cfg)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			for k, v := range args.Fields {
				body[k] = v
			}
			if !args.Execute {
				return planResult("update", noun, args.Identifier, id, body)
			}
			data, err := client.Update(ctx, endpoint+"/"+id, map[string]any{"fields": args.Fields})
			if err != nil {
				return errorResult(fmt.Sprintf("updating %s: %v", noun, err)), nil, nil
			}
			flattened := mcpFlattenAssetFields([]json.RawMessage{data})
			if len(flattened) > 0 {
				return textResult(string(flattened[0])), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, prefix+"_delete", fmt.Sprintf("Delete a JumpCloud %s. Set execute=true to delete; otherwise returns a plan.", noun),
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, cfg)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", noun, args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, endpoint+"/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting %s: %v", noun, err)), nil, nil
			}
			return textResult(fmt.Sprintf("%s %q deleted successfully.", noun, args.Identifier)), nil, nil
		},
	)
}

// mcpFlattenAssetFields flattens the nested asset field structure for MCP tool output.
func mcpFlattenAssetFields(data []json.RawMessage) []json.RawMessage {
	result := make([]json.RawMessage, 0, len(data))
	for _, raw := range data {
		var obj struct {
			ID     string `json:"id"`
			Fields map[string]struct {
				Value json.RawMessage `json:"value"`
			} `json:"fields"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil {
			result = append(result, raw)
			continue
		}
		if obj.Fields == nil {
			result = append(result, raw)
			continue
		}
		flat := map[string]any{"id": obj.ID}
		for label, field := range obj.Fields {
			flat[label] = mcpFlattenAssetValue(field.Value)
		}
		b, err := json.Marshal(flat)
		if err != nil {
			result = append(result, raw)
			continue
		}
		result = append(result, b)
	}
	return result
}

func mcpFlattenAssetValue(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var ref struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &ref); err == nil && ref.Name != "" && ref.Type == "select" {
		return ref.Name
	}
	var refs []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &refs); err == nil && len(refs) > 0 && refs[0].Name != "" {
		names := make([]string, len(refs))
		for i, r := range refs {
			names[i] = r.Name
		}
		return names
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var v any
	if err := json.Unmarshal(raw, &v); err == nil {
		return v
	}
	return string(raw)
}

func (s *Server) registerLDAPTools() {
	addTypedTool(s, "ldap_list", "List all JumpCloud LDAP servers. Returns objects with id, name, userLockoutAction, userPasswordExpirationAction.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/ldapservers", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing LDAP servers: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "ldap_get", "Get a single JumpCloud LDAP server by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/ldapservers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting LDAP server: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ldap_create", "Create a JumpCloud LDAP server — the hosted LDAP directory endpoint that legacy apps and appliances can bind against.",
		func(ctx context.Context, req *mcp.CallToolRequest, args ldapCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name": args.Name,
			}
			if args.UserLockoutAction != "" {
				body["userLockoutAction"] = args.UserLockoutAction
			}
			if args.UserPasswordExpirationAction != "" {
				body["userPasswordExpirationAction"] = args.UserPasswordExpirationAction
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "LDAP server", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/ldapservers", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating LDAP server: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ldap_update", "Update a JumpCloud LDAP server. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args ldapUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.UserLockoutAction != "" {
				body["userLockoutAction"] = args.UserLockoutAction
			}
			if args.UserPasswordExpirationAction != "" {
				body["userPasswordExpirationAction"] = args.UserPasswordExpirationAction
			}
			if !args.Execute {
				return planResult("update", "LDAP server", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/ldapservers/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating LDAP server: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ldap_delete", "Delete a JumpCloud LDAP server. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "LDAP server", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/ldapservers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting LDAP server: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("LDAP server %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	// --- Samba Domains (sub-resource of LDAP servers) ---

	addTypedTool(s, "ldap_samba_domains_list", "List samba domains for a JumpCloud LDAP server.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			ldapID, err := r.Resolve(ctx, args.Identifier, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/ldapservers/"+ldapID+"/sambadomains", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing samba domains: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "ldap_samba_domain_get", "Get a specific samba domain for a JumpCloud LDAP server.",
		func(ctx context.Context, req *mcp.CallToolRequest, args sambaDomainGetInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			ldapID, err := r.Resolve(ctx, args.LDAPServer, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/ldapservers/"+ldapID+"/sambadomains/"+args.DomainID)
			if err != nil {
				return errorResult(fmt.Sprintf("getting samba domain: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ldap_samba_domain_create", "Create a samba domain for a JumpCloud LDAP server. Set execute=true to create; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args sambaDomainCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			ldapID, err := r.Resolve(ctx, args.LDAPServer, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{
				"name": args.Name,
				"sid":  args.SID,
			}
			if !args.Execute {
				return planResult("create", "samba domain", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/ldapservers/"+ldapID+"/sambadomains", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating samba domain: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ldap_samba_domain_update", "Update a samba domain for a JumpCloud LDAP server. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args sambaDomainUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			ldapID, err := r.Resolve(ctx, args.LDAPServer, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				changed := map[string]any{}
				if args.Name != "" {
					changed["name"] = args.Name
				}
				if args.SID != "" {
					changed["sid"] = args.SID
				}
				return planResult("update", "samba domain", args.DomainID, args.DomainID, changed)
			}
			// The samba-domain PUT is a full replace, so fetch the current
			// domain and merge the changed fields on top before writing.
			current, err := client.Get(ctx, "/ldapservers/"+ldapID+"/sambadomains/"+args.DomainID)
			if err != nil {
				return errorResult(fmt.Sprintf("fetching current samba domain: %v", err)), nil, nil
			}
			var cur struct {
				Name string `json:"name"`
				SID  string `json:"sid"`
			}
			if err := json.Unmarshal(current, &cur); err != nil {
				return errorResult(fmt.Sprintf("decoding current samba domain: %v", err)), nil, nil
			}
			body := map[string]any{"name": cur.Name, "sid": cur.SID}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.SID != "" {
				body["sid"] = args.SID
			}
			data, err := client.Update(ctx, "/ldapservers/"+ldapID+"/sambadomains/"+args.DomainID, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating samba domain: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ldap_samba_domain_delete", "Delete a samba domain from a JumpCloud LDAP server. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args sambaDomainDeleteInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			ldapID, err := r.Resolve(ctx, args.LDAPServer, resolve.LDAPServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "samba domain", args.DomainID, args.DomainID, nil)
			}
			_, err = client.Delete(ctx, "/ldapservers/"+ldapID+"/sambadomains/"+args.DomainID)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting samba domain: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Samba domain %q deleted successfully.", args.DomainID)), nil, nil
		},
	)
}

func (s *Server) registerADTools() {
	addTypedTool(s, "ad_list", "List all JumpCloud Active Directory integrations. Returns objects with id, domain, useCase, groupsEnabled, delegationState.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/activedirectories", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing Active Directory integrations: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "ad_get", "Get a single JumpCloud Active Directory integration by domain or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ActiveDirectoryConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/activedirectories/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting Active Directory: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ad_create", "Create a new JumpCloud Active Directory integration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args adCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"domain": args.Domain,
			}
			if args.UseCase != "" {
				body["useCase"] = args.UseCase
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "Active Directory integration", args.Domain, "", body)
			}
			data, err := client.Create(ctx, "/activedirectories", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating Active Directory: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ad_update", "Update a JumpCloud Active Directory integration. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args adUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ActiveDirectoryConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.UseCase != "" {
				body["useCase"] = args.UseCase
			}
			if args.GroupsEnabled != nil {
				body["groupsEnabled"] = *args.GroupsEnabled
			}
			if !args.Execute {
				return planResult("update", "Active Directory", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/activedirectories/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating Active Directory: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "ad_delete", "Delete a JumpCloud Active Directory integration. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ActiveDirectoryConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "Active Directory", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/activedirectories/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting Active Directory: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Active Directory %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerOrgTools() {
	addTypedTool(s, "org_list", "List JumpCloud organizations. Returns objects with _id, displayName, created.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/organizations", api.ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing organizations: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "org_get", "Get a JumpCloud organization by ID — the tenant's own settings, name, and identifier. Most API keys see exactly one org.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/organizations/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting organization: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "org_settings", "View the full settings for a JumpCloud organization.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/organizations/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting organization settings: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "org_update", "Update a JumpCloud organization. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args orgUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["displayName"] = args.Name
			}
			if args.SettingsJSON != "" {
				var settings map[string]any
				if err := json.Unmarshal([]byte(args.SettingsJSON), &settings); err != nil {
					return errorResult(fmt.Sprintf("invalid settings_json: %v", err)), nil, nil
				}
				body["settings"] = settings
			}
			if !args.Execute {
				return planResult("update", "organization", args.ID, args.ID, body)
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Update(ctx, "/organizations/"+args.ID, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating organization: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)
}

func (s *Server) registerAdminTools() {
	addTypedTool(s, "admins_list", "List all JumpCloud administrators. Returns objects with id, email, role, enableMultiFactor.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/users", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing admins: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "admins_get", "Get a single JumpCloud administrator by email or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.AdminConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/users/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting admin: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "admins_create", "Create a JumpCloud administrator — grant someone console access, add an admin, invite an IT teammate. Distinct from a directory USER: an administrator manages JumpCloud itself. The new admin is emailed an invitation.",
		func(ctx context.Context, req *mcp.CallToolRequest, args adminCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"email": args.Email,
			}
			if args.Role != "" {
				body["roleName"] = args.Role
			}
			if args.EnableMFA {
				body["enableMultiFactor"] = true
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "administrator", args.Email, "", body)
			}
			data, err := client.Create(ctx, "/users", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating admin: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "admins_update", "Update a JumpCloud administrator. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args adminUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.AdminConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Role != "" {
				body["roleName"] = args.Role
			}
			if args.EnableMFA != nil {
				body["enableMultiFactor"] = *args.EnableMFA
			}
			if !args.Execute {
				return planResult("update", "admin", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/users/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating admin: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "admins_delete", "Delete a JumpCloud administrator. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.AdminConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "admin", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/users/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting admin: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Admin %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerAppsTools() {
	addTypedTool(s, "apps_list", "List all JumpCloud SSO applications. Each has _id, name (the catalog connector key), displayLabel (the title users see), sso.type (saml, oidc or bookmark), active and aiReady. The API cannot filter on the SSO type; filter the returned list instead.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/applications", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing applications: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "apps_get", "Get a single JumpCloud SSO application by title (display label), connector key, or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.ApplicationConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/applications/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "apps_create", "Create a JumpCloud SSO application — add a SAML or OIDC app, connect a SaaS tool for single sign-on. See app_templates for the catalog of preconfigured connectors.",
		func(ctx context.Context, req *mcp.CallToolRequest, args appCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			// name is the catalog connector key; sso_type is ignored because
			// JumpCloud ignores it (see internal/appupdate).
			body := map[string]any{}
			if args.Fields != "" {
				extra, err := appupdate.ParseFields(args.Fields, "fields", "config")
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				for k, v := range extra {
					body[k] = v
				}
			}
			body["name"] = args.Name
			if args.DisplayLabel != "" {
				body["displayLabel"] = args.DisplayLabel
			}
			if args.SsoURL != "" {
				body["ssoUrl"] = args.SsoURL
			}
			if args.Config != "" {
				cfg, err := appupdate.ParseConfig(args.Config, "config", "fields")
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				body[appupdate.ConfigField] = cfg
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "SSO application", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/applications", body)
			if err != nil {
				if appupdate.IsUnknownConnector(err) {
					return errorResult(fmt.Sprintf("creating application: %v: %s", err, appupdate.UnknownConnectorHint(args.Name, "display_label"))), nil, nil
				}
				return errorResult(fmt.Sprintf("creating application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "apps_update", "Update an existing JumpCloud SSO application. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args appUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.ApplicationConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				return errorResult(appupdate.ErrNameImmutable.Error() + " (display_label)"), nil, nil
			}
			if args.Fields != "" {
				extra, err := appupdate.ParseFields(args.Fields, "fields", "config")
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				for k, v := range extra {
					body[k] = v
				}
			}
			if args.DisplayLabel != "" {
				body["displayLabel"] = args.DisplayLabel
			}
			if args.Config != "" {
				cfg, err := appupdate.ParseConfig(args.Config, "config", "fields")
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				body[appupdate.ConfigField] = cfg
			}
			if args.AIReady != nil {
				body[aiready.Field] = *args.AIReady
			}
			if len(body) == 0 {
				return errorResult("nothing to update: give display_label, config, fields or aiReady"), nil, nil
			}
			if !args.Execute {
				return planResult("update", "application", args.Identifier, id, body)
			}
			// JumpCloud ignores a PUT without name and ssoUrl (200, nothing
			// applied), so send the whole app with the changes overlaid.
			data, err := appupdate.Apply(ctx, client, id, body, aiready.Field)
			if err != nil {
				return errorResult(fmt.Sprintf("updating application: %v", err)), nil, nil
			}
			if args.AIReady != nil {
				if err := aiready.CheckApplied(data, *args.AIReady); err != nil {
					return errorResult(err.Error()), nil, nil
				}
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "apps_delete", "Permanently delete a JumpCloud SSO application. Set execute=true to delete; otherwise returns a plan. IRREVERSIBLE.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.ApplicationConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "application", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/applications/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting application: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Application %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

// graphTargetAliases maps user-friendly target type aliases to V2 API parameter values.
var graphTargetAliases = map[string]string{
	"device":       "system",
	"device_group": "system_group",
}

func (s *Server) registerGraphTools() {
	addTypedTool(s, "graph_traverse", "Traverse JumpCloud graph associations between resources. Source types: user, device, user_group, device_group, application.",
		func(ctx context.Context, req *mcp.CallToolRequest, args graphTraverseInput) (*mcp.CallToolResult, any, error) {
			sourceType, identifier, err := parseGraphFrom(args.From)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}

			// Map target aliases.
			apiTarget := args.To
			if mapped, ok := graphTargetAliases[apiTarget]; ok {
				apiTarget = mapped
			}

			prefix, sourceID, err := resolveGraphSource(ctx, sourceType, identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("resolving source: %v", err)), nil, nil
			}

			endpoint := prefix + "/" + sourceID + "/associations?targets=" + apiTarget
			v2Client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
			}
			result, err := v2Client.ListAll(ctx, endpoint, api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("traversing graph: %v", err)), nil, nil
			}
			data := flattenAssociations(result.Data)
			return rawListPage(data)
		},
	)

	addTypedTool(s, "graph_bind", "Create an association between two JumpCloud resources. Set execute=true to bind; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args graphBindInput) (*mcp.CallToolResult, any, error) {
			return s.runGraphManageTool(ctx, args.From, args.To, "add", args.Execute)
		},
	)

	addTypedTool(s, "graph_unbind", "Remove an association between two JumpCloud resources. Set execute=true to unbind; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args graphBindInput) (*mcp.CallToolResult, any, error) {
			return s.runGraphManageTool(ctx, args.From, args.To, "remove", args.Execute)
		},
	)
}

func (s *Server) runGraphManageTool(ctx context.Context, from, to, op string, execute bool) (*mcp.CallToolResult, any, error) {
	if s.readOnly {
		return errorResult("server is in read-only mode"), nil, nil
	}

	sourceType, sourceIdent, err := parseGraphFrom(from)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}

	targetType, targetIdent, err := parseGraphTarget(to)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}

	// Map target aliases.
	apiTarget := targetType
	if mapped, ok := graphTargetAliases[targetType]; ok {
		apiTarget = mapped
	}

	prefix, sourceID, err := resolveGraphSource(ctx, sourceType, sourceIdent)
	if err != nil {
		return errorResult(fmt.Sprintf("resolving source: %v", err)), nil, nil
	}

	targetID, err := resolveGraphTarget(ctx, targetType, targetIdent)
	if err != nil {
		return errorResult(fmt.Sprintf("resolving target: %v", err)), nil, nil
	}

	if !execute {
		action := "bind"
		if op == "remove" {
			action = "unbind"
		}
		effects := map[string]string{
			"operation": op,
			"source":    sourceType + "/" + sourceID,
			"target":    apiTarget + "/" + targetID,
		}
		return planResult(action, "graph association", from+" -> "+to, sourceID, effects)
	}

	body := map[string]string{
		"op":   op,
		"type": apiTarget,
		"id":   targetID,
	}
	v2Client, err := newV2ClientFunc()
	if err != nil {
		return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
	}
	_, err = v2Client.Create(ctx, prefix+"/"+sourceID+"/associations", body)
	if err != nil {
		return errorResult(fmt.Sprintf("%s graph association: %v", op, err)), nil, nil
	}
	verb := "bound"
	if op == "remove" {
		verb = "unbound"
	}
	return textResult(fmt.Sprintf("Successfully %s %s -> %s.", verb, from, to)), nil, nil
}

// parseGraphFrom splits a "type:identifier" string for graph source.
func parseGraphFrom(from string) (string, string, error) {
	parts := strings.SplitN(from, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid from format %q — expected type:name-or-id (e.g. user:jdoe)", from)
	}
	return parts[0], parts[1], nil
}

// parseGraphTarget splits a "type:identifier" string for graph target in bind/unbind.
func parseGraphTarget(to string) (string, string, error) {
	parts := strings.SplitN(to, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid to format %q — expected type:name-or-id (e.g. application:Slack)", to)
	}
	return parts[0], parts[1], nil
}

// resolveGraphSource resolves a graph source type and identifier to an API endpoint prefix and ID.
func resolveGraphSource(ctx context.Context, sourceType, identifier string) (string, string, error) {
	switch sourceType {
	case "user":
		client, err := newV1ClientFunc()
		if err != nil {
			return "", "", err
		}
		id, err := resolveV1(ctx, client, identifier, resolve.UserConfig)
		return "/users", id, err
	case "device":
		client, err := newV1ClientFunc()
		if err != nil {
			return "", "", err
		}
		id, err := resolveV1(ctx, client, identifier, resolve.DeviceConfig)
		return "/systems", id, err
	case "user_group":
		client, err := newV2ClientFunc()
		if err != nil {
			return "", "", err
		}
		r := resolve.NewV2Resolver(client)
		id, err := r.Resolve(ctx, identifier, resolve.UserGroupConfig)
		return "/usergroups", id, err
	case "device_group":
		client, err := newV2ClientFunc()
		if err != nil {
			return "", "", err
		}
		r := resolve.NewV2Resolver(client)
		id, err := r.Resolve(ctx, identifier, resolve.DeviceGroupConfig)
		return "/systemgroups", id, err
	case "application":
		client, err := newV1ClientFunc()
		if err != nil {
			return "", "", err
		}
		id, err := resolveV1(ctx, client, identifier, resolve.ApplicationConfig)
		return "/applications", id, err
	}
	return "", "", fmt.Errorf("unsupported source type %q — valid types: user, device, user_group, device_group, application", sourceType)
}

// resolveGraphTarget resolves a graph target type and identifier to an ID.
// For known source types with name resolution, uses the appropriate resolver.
// For other types, requires a 24-char hex ID.
func resolveGraphTarget(ctx context.Context, targetType, identifier string) (string, error) {
	// Try resolving as a known source type first.
	_, id, err := resolveGraphSource(ctx, targetType, identifier)
	if err == nil {
		return id, nil
	}
	// For types without name resolution, the identifier must be a raw ID.
	if resolve.IsID(identifier) {
		return identifier, nil
	}
	return "", fmt.Errorf("target type %q does not support name resolution — provide a 24-character hex ID", targetType)
}

// flattenAssociations transforms graph association objects from nested form
// {"to":{"type":"...","id":"..."}} to flat form {"type":"...","id":"..."}.
func flattenAssociations(data []json.RawMessage) []json.RawMessage {
	result := make([]json.RawMessage, 0, len(data))
	for _, raw := range data {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			result = append(result, raw)
			continue
		}
		toRaw, ok := m["to"]
		if !ok {
			result = append(result, raw)
			continue
		}
		var toObj map[string]json.RawMessage
		if err := json.Unmarshal(toRaw, &toObj); err != nil {
			result = append(result, raw)
			continue
		}
		flat := make(map[string]json.RawMessage)
		for k, v := range m {
			if k != "to" {
				flat[k] = v
			}
		}
		for k, v := range toObj {
			flat[k] = v
		}
		out, err := json.Marshal(flat)
		if err != nil {
			result = append(result, raw)
			continue
		}
		result = append(result, out)
	}
	return result
}

func (s *Server) registerRecipeTools() {
	// recipe_list: catalog of built-in + user recipes with the metadata a
	// caller needs to construct a parameter form (Parameters[]) and a step
	// preview (step names + counts). Read-only; safe under --read-only.
	addToolWithMetaTyped(s, "recipe_list",
		"List all available jc recipes (built-in + user recipes from ~/.config/jc/recipes/). "+
			"Returns each recipe's name, description, parameters, step list, and source (\"builtin\" or \"user\"). "+
			"Pair with recipe_run to either preview (execute: false) or execute (execute: true) a chosen recipe.",
		nil,
		func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
			data, err := fetchRecipeListData()
			if err != nil {
				return errorResult(fmt.Sprintf("listing recipes: %v", err)), nil, nil
			}
			res, err := jsonResult(data)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return res, nil, nil
		},
	)

	addTypedTool(s, "recipe_run",
		"Run a named jc recipe with parameters. Recipes are multi-step automated workflows. "+
			"Without execute: true, returns a structured plan (rendered commands per step) and never calls the JumpCloud API. "+
			"With execute: true, dispatches each step to the CLI command tree and returns an ExecutionResult with per-step status. "+
			"execution.status is success, partial (a continue_on_error step failed; later steps still ran) or failed (stopped at a step); "+
			"only success means every step ran cleanly, and partial and failed runs are NOT reported as tool errors. "+
			"Execute: true routes through the step-up auth gate (Touch ID / TTY prompt) and the audit log just like users_delete.",
		func(ctx context.Context, req *mcp.CallToolRequest, args recipeRunInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly && args.Execute {
				return errorResult("server is in read-only mode; recipe_run with execute=true is not allowed"), nil, nil
			}
			recipes, err := recipe.LoadAll()
			if err != nil {
				return errorResult(fmt.Sprintf("loading recipes: %v", err)), nil, nil
			}
			r, err := recipe.Resolve(recipes, args.Name)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if r == nil {
				names := make([]string, 0, len(recipes))
				for _, rec := range recipes {
					names = append(names, rec.Name)
				}
				return errorResult(fmt.Sprintf("recipe %q not found. Available recipes: %s", args.Name, strings.Join(names, ", "))), nil, nil
			}
			params := args.Params
			if params == nil {
				params = map[string]string{}
			}

			if !args.Execute {
				// Plan-only path. Preserves the pre-KLA-406 behavior so
				// callers that omit execute: true still get a safe preview.
				plans, err := r.Plan(params)
				if err != nil {
					return errorResult(fmt.Sprintf("planning recipe: %v", err)), nil, nil
				}
				res, err := jsonResult(plans)
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				return res, nil, nil
			}

			// Execute path. The dispatcher is wired at MCP server startup
			// by cmd.runMcpServe; tests that exercise execute: true must
			// set mcp.RecipeDispatcher explicitly. Nil-check fails closed
			// with a clear message rather than panicking.
			if RecipeDispatcher == nil {
				return errorResult("recipe execution is not wired into this MCP server instance (RecipeDispatcher is nil). " +
					"This is a server-config issue, not a recipe issue; restart the server via 'jc mcp serve'."), nil, nil
			}
			// Capture progress to a buffer so the operator can see the
			// step-by-step "[1/N] step... done" trace alongside the
			// structured ExecutionResult.
			var progress bytes.Buffer
			result, err := r.Execute(RecipeDispatcher, params, &progress)
			if err != nil {
				return errorResult(fmt.Sprintf("executing recipe: %v", err)), nil, nil
			}
			res, err := jsonResult(map[string]any{
				"execution": result,
				"progress":  progress.String(),
			})
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return res, nil, nil
		},
	)
}

// recipeListEntry is the per-recipe shape returned by recipe_list and
// surfaced in the recipe_runner_view initial payload. Includes everything
// the iframe form needs to render an input control per parameter and a
// scannable step preview.
type recipeListEntry struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Author      string             `json:"author,omitempty"`
	Version     string             `json:"version,omitempty"`
	Tags        []string           `json:"tags,omitempty"`
	Parameters  []recipe.Parameter `json:"parameters,omitempty"`
	StepCount   int                `json:"step_count"`
	StepNames   []string           `json:"step_names,omitempty"`
	Source      string             `json:"source"` // "builtin" or "user"
}

// recipeListData is the response shape for the recipe_list tool and the
// recipe_runner_view MCP App's initial payload.
type recipeListData struct {
	Recipes []recipeListEntry `json:"recipes"`
	// Warnings names user recipe files that failed to parse and were skipped.
	Warnings []string `json:"warnings,omitempty"`
	// ReadOnly is set by the recipe runner app when the server is read-only:
	// recipe_run is not listed there, so the app disables Plan and Run
	// instead of showing the raw tool error.
	ReadOnly bool `json:"read_only,omitempty"`
}

// fetchRecipeListData enumerates the recipe catalog (built-in first, then
// user) and shapes it for the MCP wire. The recipe.LoadAll function already
// merges both sources; we re-walk the user directory only to label each
// entry with its source for the UI.
func fetchRecipeListData() (*recipeListData, error) {
	all, err := recipe.LoadAll()
	if err != nil {
		return nil, err
	}
	// Identify user-defined recipes by their presence on disk under the
	// user recipe dir. recipe.LoadAll doesn't expose source per entry, so
	// we list the user dir once and check names against it.
	userNames := map[string]bool{}
	var warnings []string
	if userRecipes, skipped, err := recipe.LoadFromDirWithSkipped(recipe.RecipesDir()); err == nil {
		for _, ur := range userRecipes {
			userNames[ur.Name] = true
		}
		for _, sk := range skipped {
			warnings = append(warnings, fmt.Sprintf("Skipped recipe file %s: %v", sk.File, sk.Err))
		}
	}

	entries := make([]recipeListEntry, 0, len(all))
	for _, r := range all {
		stepNames := make([]string, 0, len(r.Steps))
		for _, s := range r.Steps {
			stepNames = append(stepNames, s.Name)
		}
		source := "builtin"
		if userNames[r.Name] {
			source = "user"
		}
		entries = append(entries, recipeListEntry{
			Name: r.Name, Description: r.Description,
			Author: r.Author, Version: r.Version, Tags: r.Tags,
			Parameters: r.Parameters,
			StepCount:  len(r.Steps),
			StepNames:  stepNames,
			Source:     source,
		})
	}
	return &recipeListData{Recipes: entries, Warnings: warnings}, nil
}

func (s *Server) registerMetaTools() {
	addTypedTool(s, "plan", "Preview what a jc command would do without executing it. Returns a structured plan showing the action, target, and effects.",
		func(ctx context.Context, req *mcp.CallToolRequest, args planInput) (*mcp.CallToolResult, any, error) {
			parts := strings.Fields(args.Command)
			if len(parts) == 0 {
				return errorResult("empty command string"), nil, nil
			}
			result := map[string]any{
				"command":     args.Command,
				"description": describeCommand(parts),
				"note":        "Use the specific tool with execute=true to perform this action.",
			}
			res, err := jsonResult(result)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return res, nil, nil
		},
	)

	addTypedTool(s, "explain", "Explain what a jc command would do in plain English. Does not execute anything.",
		func(ctx context.Context, req *mcp.CallToolRequest, args explainInput) (*mcp.CallToolResult, any, error) {
			parts := strings.Fields(args.Command)
			if len(parts) == 0 {
				return errorResult("empty command string"), nil, nil
			}
			explanation := describeCommand(parts)
			return textResult(explanation), nil, nil
		},
	)
}

// --- Helper functions ---

func resolveV1(ctx context.Context, client *api.V1Client, identifier string, cfg resolve.ResourceConfig) (string, error) {
	r := resolve.NewResolver(client)
	return r.Resolve(ctx, identifier, cfg)
}

func buildV1ListOptions(args listInput) (api.ListOptions, error) {
	opts := api.ListOptions{
		Limit: args.Limit,
		Sort:  args.Sort,
	}
	if len(args.Filter) > 0 {
		exprs, err := filter.ParseAll(args.Filter)
		if err != nil {
			return opts, fmt.Errorf("invalid filter: %w", err)
		}
		opts.Filter = filter.ToV1Queries(exprs)
	}
	return opts, nil
}

func buildV2ListOptions(args listInput) (api.V2ListOptions, error) {
	opts := api.V2ListOptions{
		Limit: args.Limit,
		Sort:  args.Sort,
	}
	if len(args.Filter) > 0 {
		exprs, err := filter.ParseAll(args.Filter)
		if err != nil {
			return opts, fmt.Errorf("invalid filter: %w", err)
		}
		opts.Filter = filter.ToV2Queries(exprs)
	}
	return opts, nil
}

func resolveTimeRange(last, start, end string) (string, string, error) {
	if last == "" && start == "" {
		return "", "", fmt.Errorf("either last or start is required for time range")
	}
	if last != "" && start != "" {
		return "", "", fmt.Errorf("last and start are mutually exclusive")
	}
	if last != "" {
		t, err := api.ParseTimeRange(last)
		if err != nil {
			return "", "", err
		}
		return t.UTC().Format("2006-01-02T15:04:05Z"), api.InsightsNowFunc().UTC().Format("2006-01-02T15:04:05Z"), nil
	}
	startTime, err := api.ParseTimeRange(start)
	if err != nil {
		return "", "", fmt.Errorf("invalid start time: %w", err)
	}
	endStr := api.InsightsNowFunc().UTC().Format("2006-01-02T15:04:05Z")
	if end != "" {
		endTime, err := api.ParseTimeRange(end)
		if err != nil {
			return "", "", fmt.Errorf("invalid end time: %w", err)
		}
		endStr = endTime.UTC().Format("2006-01-02T15:04:05Z")
	}
	return startTime.UTC().Format("2006-01-02T15:04:05Z"), endStr, nil
}

// rawListResult creates a JSON result from raw API response items.
// List envelopes: `returned` always, `total` only when it is a real total.
//
// `total` used to mean two different things depending on which tool produced
// it. 52 call sites passed len(data) — "how many I am handing you" — and 13
// passed the API's own count — "how many exist". Same key, no error when read
// wrong, so a consumer paging on it looped correctly against users_list and
// stopped early against groups_*. The tenant has at least 8 user groups while
// groups_user_list(limit:2) reported total:2.
//
// This is the user_view.mfa collision at the envelope level, and it is fixed
// the same way: one key, one meaning. `returned` is always the length of this
// page. `total` appears ONLY when the API reported a grand total, and is
// absent otherwise — absent says "unknown" honestly, where a self-referential
// count said "this is all of them" and was often wrong.
//
// Existing consumers are no worse off: a tool that previously reported
// total == len(data) stopped paging there anyway, and now stops because the
// field is absent rather than because it was misinformed.

// rawListResult returns a page whose grand total is KNOWN — the API reported
// it, so a caller may page against it.
func rawListResult(data []json.RawMessage, total int) (*mcp.CallToolResult, any, error) {
	return listEnvelope(data, &total)
}

// rawListPage returns a page whose grand total is NOT known. Pass the data
// only: the envelope reports how many came back and says nothing it cannot
// support.
func rawListPage(data []json.RawMessage) (*mcp.CallToolResult, any, error) {
	return listEnvelope(data, nil)
}

func listEnvelope(data []json.RawMessage, total *int) (*mcp.CallToolResult, any, error) {
	if data == nil {
		data = []json.RawMessage{}
	}
	result := map[string]any{
		"data":     data,
		"returned": len(data),
	}
	if total != nil {
		result["total"] = *total
	}
	res, err := jsonResult(result)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return res, nil, nil
}

// planResult creates a plan preview result for destructive operations.
// PlanShapeDoc describes what a write tool returns when execute is not set.
//
// 21 tools changed to plan-by-default at once, and none of their descriptions
// said what a plan looks like — "returns a plan" leaves the next consumer
// guessing at the keys. Stated once and reused, so the answer cannot drift
// between tools the way `total` did.
const PlanShapeDoc = "Without execute it returns a plan: {plan:true, action, resource, target, resolved_id} " +
	"plus effects where the change has any. Nothing is written. Call again with execute=true to apply."

func planResult(action, resource, identifier, resolvedID string, effects any) (*mcp.CallToolResult, any, error) {
	plan := map[string]any{
		"plan":        true,
		"action":      action,
		"resource":    resource,
		"target":      identifier,
		"resolved_id": resolvedID,
		"message":     fmt.Sprintf("This would %s %s %q (ID: %s). Pass execute=true to proceed.", action, resource, identifier, resolvedID),
	}
	if effects != nil {
		plan["effects"] = effects
	}
	res, err := jsonResult(plan)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return res, nil, nil
}

// describeCommand generates a plain-English description of a jc command.
func describeCommand(parts []string) string {
	if len(parts) == 0 {
		return "Empty command."
	}

	descriptions := map[string]map[string]string{
		"users": {
			"list":           "List all JumpCloud system users with optional filtering and sorting.",
			"get":            "Retrieve a single JumpCloud user by username or ID.",
			"create":         "Create a new JumpCloud user account.",
			"update":         "Update fields on an existing JumpCloud user.",
			"delete":         "Permanently delete a JumpCloud user. This removes the user from all groups and unbinds all devices. IRREVERSIBLE.",
			"search":         "Search for users by keyword across username, email, firstname, and lastname.",
			"lock":           "Lock a user account, preventing login.",
			"unlock":         "Unlock a previously locked user account.",
			"reset-mfa":      "Reset MFA/TOTP enrollment. The user will need to re-enroll their authenticator.",
			"reset-password": "Trigger a password reset email to the user.",
		},
		"devices": {
			"list":    "List all JumpCloud-managed devices (systems) with optional filtering.",
			"get":     "Retrieve a single device by hostname or ID.",
			"update":  "Update settings on an existing JumpCloud device.",
			"delete":  "Remove a device record from JumpCloud.",
			"search":  "Search for devices by keyword across hostname, displayName, os, serialNumber.",
			"lock":    "Send an MDM lock command to the device.",
			"restart": "Send an MDM restart command to the device.",
			"erase":   "Send an MDM erase (wipe) command to the device. EXTREMELY DESTRUCTIVE — wipes all data.",
		},
		"groups": {
			"list":          "List all user groups and device groups.",
			"add-member":    "Add a user or device to a group.",
			"remove-member": "Remove a user or device from a group.",
			"user":          "Manage JumpCloud user groups (list, get, create, update, delete).",
			"device":        "Manage JumpCloud device groups (list, get, create, update, delete).",
		},
		"insights": {
			"query":    "Query Directory Insights events (audit log) for a given service and time range.",
			"count":    "Count events matching criteria without returning full records.",
			"distinct": "Get distinct values for a field from Directory Insights events.",
		},
		"commands": {
			"list":    "List all JumpCloud commands.",
			"get":     "Retrieve a single JumpCloud command by name or ID.",
			"create":  "Create a new JumpCloud command.",
			"update":  "Update an existing JumpCloud command.",
			"delete":  "Permanently delete a JumpCloud command. IRREVERSIBLE.",
			"results": "List execution results for a command showing exit codes, stdout, stderr.",
			"run":     "Trigger a command to run on specified devices or device groups.",
		},
		"policies": {
			"list":    "List all JumpCloud policies with name, type, and OS target.",
			"get":     "Retrieve a single JumpCloud policy by name or ID.",
			"create":  "Create a new JumpCloud policy from a template.",
			"update":  "Update an existing JumpCloud policy.",
			"delete":  "Permanently delete a JumpCloud policy. IRREVERSIBLE.",
			"results": "List policy application results per device.",
		},
		"auth-policies": {
			"list":         "List all JumpCloud authentication policies for conditional access.",
			"get":          "Get an authentication policy by name or ID.",
			"create":       "Create a new authentication policy with conditions and targets.",
			"update":       "Update an existing authentication policy.",
			"delete":       "Delete an authentication policy. IRREVERSIBLE.",
			"enable":       "Enable a disabled authentication policy.",
			"disable":      "Disable an authentication policy.",
			"simulate":     "Simulate whether a user would be allowed/denied by a policy.",
			"blast-radius": "Show which users are affected by a policy.",
		},
		"apps": {
			"list":   "List all JumpCloud SSO applications.",
			"get":    "Retrieve a single SSO application by name or ID.",
			"create": "Create a new SSO application.",
			"update": "Update an existing SSO application.",
			"delete": "Permanently delete an SSO application. IRREVERSIBLE.",
		},
		"graph": {
			"traverse": "Traverse JumpCloud graph associations between resources.",
			"bind":     "Create an association between two JumpCloud resources.",
			"unbind":   "Remove an association between two JumpCloud resources.",
		},
		"iplists": {
			"list":   "List all JumpCloud IP lists used by authentication policies.",
			"get":    "Get an IP list by name or ID.",
			"create": "Create a new IP list with IP entries.",
			"update": "Update an existing IP list.",
			"delete": "Delete an IP list. IRREVERSIBLE.",
		},
		"identity-providers": {
			"list":   "List all JumpCloud identity providers for SSO federation.",
			"get":    "Get an identity provider by name or ID.",
			"create": "Create a new identity provider (OIDC, GOOGLE, OKTA, AZURE).",
			"update": "Update an existing identity provider.",
			"delete": "Delete an identity provider. IRREVERSIBLE.",
		},
		"software": {
			"list":   "List all JumpCloud software apps.",
			"get":    "Get a software app by name or ID.",
			"create": "Create a new software app with package settings.",
			"update": "Update an existing software app.",
			"delete": "Delete a software app. IRREVERSIBLE.",
		},
		"ldap": {
			"list":   "List all JumpCloud LDAP servers.",
			"get":    "Get an LDAP server by name or ID.",
			"create": "Create a new LDAP server.",
			"update": "Update an existing LDAP server.",
			"delete": "Delete an LDAP server. IRREVERSIBLE.",
		},
		"ad": {
			"list":   "List all JumpCloud Active Directory integrations.",
			"get":    "Get an Active Directory integration by domain or ID.",
			"create": "Create a new Active Directory integration.",
			"update": "Update an existing Active Directory integration.",
			"delete": "Delete an Active Directory integration. IRREVERSIBLE.",
		},
		"org": {
			"list": "List JumpCloud organizations.",
			"get":  "Get organization details by ID.",
		},
		"admins": {
			"list":   "List all JumpCloud administrators.",
			"get":    "Get an administrator by email or ID.",
			"create": "Create a new administrator account.",
			"update": "Update an administrator's role or settings.",
			"delete": "Delete an administrator account. IRREVERSIBLE.",
		},
		"recipe": {
			"run": "Execute a multi-step automated recipe with parameters.",
		},
	}

	resource := parts[0]
	if resourceDescs, ok := descriptions[resource]; ok {
		if len(parts) > 1 {
			verb := parts[1]
			if desc, ok := resourceDescs[verb]; ok {
				return desc
			}
		}
		return fmt.Sprintf("Manage JumpCloud %s.", resource)
	}
	return fmt.Sprintf("Run jc command: %s", strings.Join(parts, " "))
}

// --- Tool infrastructure (addTool, addTypedTool, result helpers) ---

// addTool wraps mcp.AddTool with rate limiting and audit logging.
// Tools that are filtered out by the allow/block list are not registered.
func (s *Server) addTool(name, description string, handler func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error)) {
	if !s.shouldRegister(name) {
		return
	}

	tool := &mcp.Tool{
		Name:        name,
		Description: description,
	}

	wrappedHandler := func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
		// Rate limit check.
		if err := s.limiter.allow(); err != nil {
			s.auditLog.log(name, req.Params.Arguments, false, err.Error())
			return errorResult(err.Error()), nil, nil
		}

		// Execute the tool.
		result, out, err := handler(ctx, req, args)

		// Audit log.
		if err != nil {
			s.auditLog.log(name, req.Params.Arguments, false, err.Error())
		} else if result != nil && result.IsError {
			errMsg := "tool error"
			if len(result.Content) > 0 {
				if tc, ok := result.Content[0].(*mcp.TextContent); ok {
					errMsg = tc.Text
				}
			}
			s.auditLog.log(name, req.Params.Arguments, false, errMsg)
		} else {
			s.auditLog.log(name, req.Params.Arguments, true, "")
		}

		return result, out, err
	}

	mcp.AddTool(s.mcpServer, tool, wrappedHandler)
	s.toolNames = append(s.toolNames, name)
}

func (s *Server) registerSystemInsightsTools() {
	addTypedTool(s, "system_insights_list_table", "Query a system insights table (e.g. os_version, disk_encryption, apps). Returns osquery data from enrolled devices.",
		func(ctx context.Context, req *mcp.CallToolRequest, args systemInsightsListInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts := api.V2ListOptions{Limit: args.Limit, Sort: args.Sort}
			if len(args.Filter) > 0 {
				exprs, parseErr := filter.ParseAll(args.Filter)
				if parseErr != nil {
					return errorResult(fmt.Sprintf("invalid filter: %v", parseErr)), nil, nil
				}
				opts.Filter = filter.ToV2Queries(exprs)
			}
			if args.SystemID != "" {
				v1Client, v1Err := newV1ClientFunc()
				if v1Err != nil {
					return errorResult(fmt.Sprintf("creating V1 client: %v", v1Err)), nil, nil
				}
				sysID, resolveErr := resolveV1(ctx, v1Client, args.SystemID, resolve.DeviceConfig)
				if resolveErr != nil {
					return errorResult(resolveErr.Error()), nil, nil
				}
				opts.Filter = append(opts.Filter, "system_id:eq:"+sysID)
			}
			result, err := client.ListAll(ctx, "/systeminsights/"+args.Table, opts)
			if err != nil {
				return errorResult(fmt.Sprintf("querying system insights: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	s.addTool("system_insights_tables", "List all available system insights table names.",
		func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			tables := []string{
				"alf", "alf_exceptions", "alf_explicit_auths", "apps", "authorized_keys",
				"azure_instance_metadata", "azure_instance_tags", "battery", "bitlocker_info",
				"browser_plugins", "certificates", "chassis_info", "chrome_extensions",
				"connectivity", "crashes", "cups_destinations", "disk_encryption", "disk_info",
				"dns_resolvers", "etc_hosts", "firefox_addons", "groups",
				"ie_extensions", "interface_addresses", "interface_details", "kernel_info",
				"launchd", "linux_packages", "logged_in_users", "logical_drives",
				"managed_policies", "mounts", "os_version", "patches", "programs",
				"python_packages", "safari_extensions", "scheduled_tasks", "secureboot",
				"services", "shadow", "shared_folders", "shared_resources",
				"sharing_preferences", "sip_config", "startup_items", "system_controls",
				"system_info", "tpm_info", "uptime", "usb_devices", "user_assist",
				"user_groups", "user_ssh_keys", "users", "wifi_networks", "wifi_status",
				"windows_security_center", "windows_security_products",
			}
			return textResult(strings.Join(tables, "\n")), nil, nil
		},
	)
}

func (s *Server) registerRADIUSTools() {
	addTypedTool(s, "radius_list", "List all RADIUS servers. Returns objects with _id, name, networkSourceIp, authPort, accountingPort.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/radiusservers", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing RADIUS servers: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "radius_get", "Get one RADIUS server by name or ID — its network address, shared secret configuration and MFA setting.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.RADIUSServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/radiusservers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting RADIUS server: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "radius_create", "Create a RADIUS server — the endpoint network gear and Wi-Fi access points authenticate users against.",
		func(ctx context.Context, req *mcp.CallToolRequest, args radiusCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"name":         args.Name,
				"sharedSecret": args.SharedSecret,
			}
			if args.AuthPort > 0 {
				body["authPort"] = args.AuthPort
			}
			if args.AccountingPort > 0 {
				body["accountingPort"] = args.AccountingPort
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "RADIUS server", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/radiusservers", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating RADIUS server: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "radius_update", "Update a RADIUS server. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args radiusUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.RADIUSServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.SharedSecret != "" {
				body["sharedSecret"] = args.SharedSecret
			}
			if args.AuthPort > 0 {
				body["authPort"] = args.AuthPort
			}
			if args.AccountingPort > 0 {
				body["accountingPort"] = args.AccountingPort
			}
			if !args.Execute {
				return planResult("update", "RADIUS server", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/radiusservers/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating RADIUS server: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "radius_delete", "Delete a RADIUS server. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveV1(ctx, client, args.Identifier, resolve.RADIUSServerConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "RADIUS server", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/radiusservers/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting RADIUS server: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("RADIUS server %q deleted successfully", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerPolicyTemplateTools() {
	addTypedTool(s, "policy_templates_list", "List all policy templates. Returns objects with id, name, description, osMetaFamily.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/policytemplates", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing policy templates: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "policy_templates_get", "Get one policy template by ID — the schema for a device policy, listing every configField it accepts and their types. Read this before creating a policy of that kind.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/policytemplates/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting policy template: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)
}

func (s *Server) registerAppleMDMTools() {
	addTypedTool(s, "apple_mdm_list", "What Apple MDM cert do we have? Do we have Apple MDM set up? Shows the org's existing Apple MDM configurations and their certificate expiry — the APNs push cert that lets JumpCloud manage Macs, iPhones and iPads, with its expiry and Apple Business Manager (ABM / DEP) linkage. A read: it changes nothing, and most orgs have zero or one.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/applemdms", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing Apple MDM configs: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "apple_mdm_get", "Get one Apple MDM configuration by name or ID — the APNs push certificate that lets JumpCloud manage Macs, iPhones and iPads, with its expiry and Apple Business Manager (ABM/DEP) linkage.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AppleMDMConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			// No GET /applemdms/{id} exists (404s on every tenant) —
			// list and match instead.
			data, err := apple_mdm.FetchMDMTenantByID(ctx, client, id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting Apple MDM config: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "apple_mdm_create", "Create an Apple MDM configuration — the APNs push certificate that lets JumpCloud manage Macs, iPhones and iPads, and the basis for Apple Business Manager (ABM) and Automated Device Enrollment (DEP). Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args appleMDMCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{"name": args.Name}
			if args.OrgName != "" {
				body["orgName"] = args.OrgName
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "Apple MDM configuration", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/applemdms", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating Apple MDM config: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "apple_mdm_update", "Update an Apple MDM configuration. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args appleMDMUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AppleMDMConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.OrgName != "" {
				body["orgName"] = args.OrgName
			}
			if !args.Execute {
				return planResult("update", "Apple MDM configuration", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/applemdms/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating Apple MDM config: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "apple_mdm_delete", "Delete an Apple MDM configuration — removes the APNs push certificate that manages Macs, iPhones and iPads. DESTRUCTIVE: every Apple device enrolled through it stops being managed, and re-enrolment needs a new certificate from Apple. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AppleMDMConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "Apple MDM configuration", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/applemdms/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting Apple MDM config: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Apple MDM configuration %q deleted successfully", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "apple_mdm_enrollment_profiles", "List enrollment profiles for an Apple MDM configuration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AppleMDMConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/applemdms/"+id+"/enrollmentprofiles", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing enrollment profiles: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "apple_mdm_devices", "List managed devices for an Apple MDM configuration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AppleMDMConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/applemdms/"+id+"/devices", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing MDM devices: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)
}

func (s *Server) registerPolicyGroupTools() {
	addTypedTool(s, "policy_groups_list", "List all policy groups. Returns objects with id, name, description.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/policygroups", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing policy groups: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "policy_groups_get", "Get one policy group by name or ID — the bundle of device policies and what it contains.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/policygroups/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting policy group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "policy_groups_create", "Create a policy group — a bundle of device policies applied together, so a set of configuration lands on a machine as one unit.",
		func(ctx context.Context, req *mcp.CallToolRequest, args policyGroupCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{"name": args.Name}
			if args.Description != "" {
				body["description"] = args.Description
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "policy group", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/policygroups", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating policy group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "policy_groups_update", "Update a policy group. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args policyGroupUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Name != "" {
				body["name"] = args.Name
			}
			if args.Description != "" {
				body["description"] = args.Description
			}
			if !args.Execute {
				return planResult("update", "policy group", args.Identifier, id, body)
			}
			data, err := client.Update(ctx, "/policygroups/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating policy group: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "policy_groups_delete", "Delete a policy group. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.PolicyGroupConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "policy group", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/policygroups/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting policy group: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Policy group %q deleted successfully", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerUserStateTools() {
	addTypedTool(s, "user_states_list", "List scheduled user state changes — pending suspensions and reactivations, with the dates they take effect. Useful for finding an offboarding already queued.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/bulk/userstates", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing user states: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "user_states_get", "Get one scheduled user state change by ID — a pending suspension or reactivation and the date it applies.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/bulk/userstates/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting user state: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "user_states_create", "Schedule a user state change (suspend or reactivate on a given date). Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args userStateCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			v1Client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V1 client: %v", err)), nil, nil
			}
			userID, err := resolveV1(ctx, v1Client, args.User, resolve.UserConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{
				"user_id":    userID,
				"state":      args.State,
				"start_date": args.StartDate,
			}
			if args.EndDate != "" {
				body["end_date"] = args.EndDate
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V2 client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("schedule", "user state change", args.User, userID, body)
			}
			data, err := client.Create(ctx, "/bulk/userstates", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating user state: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "user_states_delete", "Delete a scheduled user state change. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "user state change", args.Identifier, args.Identifier, nil)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			_, err = client.Delete(ctx, "/bulk/userstates/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting user state: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("User state change %q deleted successfully", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerGsuiteTools() {
	addTypedTool(s, "gsuite_list", "List all JumpCloud Google Workspace (G Suite) integrations.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/gsuites", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing G Suite integrations: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "gsuite_get", "Get a single JumpCloud G Suite integration by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.GsuiteConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/gsuites/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting G Suite integration: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "gsuite_translation_rules", "List translation rules for a G Suite integration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.GsuiteConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/gsuites/"+id+"/translationrules", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing translation rules: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "gsuite_import_users", "List importable users from a G Suite integration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.GsuiteConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/gsuites/"+id+"/import/users", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing importable users: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)
}

func (s *Server) registerOffice365Tools() {
	addTypedTool(s, "office365_list", "List the org's Office 365 / Microsoft 365 integrations — the tenants JumpCloud syncs users into for Entra ID and Exchange.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/office365s", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing Office 365 integrations: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "office365_get", "Get a single JumpCloud Office 365 integration by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.Office365Config)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/office365s/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting Office 365 integration: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "office365_translation_rules", "List translation rules for an Office 365 integration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.Office365Config)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/office365s/"+id+"/translationrules", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing translation rules: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "office365_import_users", "List importable users from an Office 365 integration.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.Office365Config)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/office365s/"+id+"/import/users", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing importable users: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)
}

func (s *Server) registerDuoTools() {
	addTypedTool(s, "duo_list", "List the org's Duo Security accounts — the connected Duo tenants available as multi-factor providers.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/duo/accounts", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing Duo accounts: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "duo_get", "Get a single JumpCloud Duo account by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.DuoAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/duo/accounts/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting Duo account: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "duo_create", "Create a JumpCloud Duo account — connects a Duo Security tenant so Duo can be used as an MFA factor.",
		func(ctx context.Context, req *mcp.CallToolRequest, args duoCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			body := map[string]any{"name": args.Name}
			if !args.Execute {
				return planResult("create", "Duo account", args.Name, "", body)
			}
			data, err := client.Create(ctx, "/duo/accounts", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating Duo account: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "duo_delete", "Delete a JumpCloud Duo account. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.DuoAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "Duo account", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/duo/accounts/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting Duo account: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Duo account %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "duo_apps", "List the Duo applications configured under a Duo account — the multi-factor integrations JumpCloud can send prompts through.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.DuoAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, fmt.Sprintf("/duo/accounts/%s/applications", id), api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing Duo applications: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "duo_app_get", "Get one Duo application by ID — the MFA integration configuration inside a Duo account.",
		func(ctx context.Context, req *mcp.CallToolRequest, args duoAppGetInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			accountID, err := r.Resolve(ctx, args.Account, resolve.DuoAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, fmt.Sprintf("/duo/accounts/%s/applications/%s", accountID, args.AppID))
			if err != nil {
				return errorResult(fmt.Sprintf("getting Duo application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "duo_app_create", "Create a Duo application inside a Duo account — the integration JumpCloud uses to send Duo multi-factor prompts.",
		func(ctx context.Context, req *mcp.CallToolRequest, args duoAppCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			accountID, err := r.Resolve(ctx, args.Account, resolve.DuoAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{
				"name":    args.Name,
				"apiHost": args.APIHost,
			}
			if !args.Execute {
				return planResult("create", "Duo application", args.Name, "", body)
			}
			data, err := client.Create(ctx, fmt.Sprintf("/duo/accounts/%s/applications", accountID), body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating Duo application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "duo_app_delete", "Delete a Duo application. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args duoAppDeleteInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			accountID, err := r.Resolve(ctx, args.Account, resolve.DuoAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "Duo application", args.AppID, args.AppID, nil)
			}
			_, err = client.Delete(ctx, fmt.Sprintf("/duo/accounts/%s/applications/%s", accountID, args.AppID))
			if err != nil {
				return errorResult(fmt.Sprintf("deleting Duo application: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Duo application %q deleted successfully.", args.AppID)), nil, nil
		},
	)
}

// addTypedTool wraps mcp.AddTool with typed input args, rate limiting, and audit logging.
// Tools that are filtered out by the allow/block list are not registered.
func addTypedTool[In any](s *Server, name, description string, handler func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error)) {
	if !s.shouldRegister(name) {
		return
	}

	tool := &mcp.Tool{
		Name:        name,
		Description: description,
	}

	wrappedHandler := func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
		// Rate limit check.
		if err := s.limiter.allow(); err != nil {
			s.auditLog.log(name, req.Params.Arguments, false, err.Error())
			return errorResult(err.Error()), nil, nil
		}

		// Step-up auth gate: any tool input carrying Execute: true is a
		// destructive operation about to fire against the JumpCloud API.
		// When the operator opted in via mcp.require_step_up_for_destructive,
		// challenge them before the call. Reflection lets a single
		// chokepoint cover all 30+ destructive tool types without a
		// per-handler hook.
		//
		// The error message names jc as the gate source and points at
		// the config key — otherwise downstream AI clients see "step-up
		// auth" and misattribute the denial to JumpCloud (suggesting
		// account-level fixes that don't apply). The follow-up sentence
		// comes from the active authenticator so the remediation matches
		// the actual channel: TTY/Touch ID say "approve the prompt", the
		// webhook authenticator says "verify the receiver" — Bugbot
		// caught the regression on PR #34 where a webhook denial still
		// served the TTY remediation text.
		if isExecutingDestructive(args) {
			if err := s.stepUp.authorize(ctx, name, destructiveTarget(args)); err != nil {
				msg := fmt.Sprintf(
					"jc blocked %s: local step-up gate (mcp.require_step_up_for_destructive) — %v. "+
						"This is a jc-side policy, not a JumpCloud requirement; %s",
					name, err, s.stepUp.remediation(err),
				)
				s.auditLog.log(name, req.Params.Arguments, false, msg)
				return errorResult(msg), nil, nil
			}
		}

		// Execute the tool.
		result, out, err := handler(ctx, req, args)

		// Audit log.
		toolFailed := err != nil || (result != nil && result.IsError)
		if err != nil {
			s.auditLog.log(name, req.Params.Arguments, false, err.Error())
		} else if result != nil && result.IsError {
			errMsg := "tool error"
			if len(result.Content) > 0 {
				if tc, ok := result.Content[0].(*mcp.TextContent); ok {
					errMsg = tc.Text
				}
			}
			s.auditLog.log(name, req.Params.Arguments, false, errMsg)
		} else {
			s.auditLog.log(name, req.Params.Arguments, true, "")
		}

		// Op-envelope signing (KLA-411): on a successful destructive op,
		// emit a signed manifest to the signed audit log. This is a
		// post-success forensic record — failures don't sign because
		// "the op didn't happen" is the truth we want recorded by the
		// regular audit log instead. Signing errors are surfaced on
		// stderr but do not roll back the op (the API call already fired).
		if !toolFailed && isExecutingDestructive(args) {
			if signErr := s.signer.sign(name, args); signErr != nil {
				fmt.Fprintf(os.Stderr, "jc: warning: failed to sign destructive-op manifest for %s: %v\n", name, signErr)
			}
		}

		return result, out, err
	}

	mcp.AddTool(s.mcpServer, tool, wrappedHandler)
	s.toolNames = append(s.toolNames, name)
}

// addTypedToolWithPreFlight is addTypedTool with an extra `preFlight`
// callback that runs BEFORE the step-up auth gate. The intended use is
// fast-fail input validation (missing required fields, semantic
// mismatches the operator must fix) that the agent can correct without
// the operator wasting a Touch ID / TTY / webhook approval on a call
// that was going to error out anyway.
//
// Cursor Bugbot PR #60 caught the original gap: apple_mdm_payloads_
// create_policy did its SupportedOS check inside the handler, AFTER
// the wrapper had already prompted for step-up. With this hook the
// same check runs at the top of the wrapper — if it returns an error,
// the gate never fires.
//
// preFlight returns nil on success and a non-nil error message on
// failure (the *mcp.CallToolResult is built here so the audit log path
// is identical to the gate-failure path).
func addTypedToolWithPreFlight[In any](s *Server, name, description string, preFlight func(In) error, handler func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error)) {
	if !s.shouldRegister(name) {
		return
	}

	tool := &mcp.Tool{
		Name:        name,
		Description: description,
	}

	wrappedHandler := func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
		if err := s.limiter.allow(); err != nil {
			s.auditLog.log(name, req.Params.Arguments, false, err.Error())
			return errorResult(err.Error()), nil, nil
		}

		// Pre-flight check — runs before the step-up gate so input
		// errors don't cost the operator a Touch ID / TTY approval.
		if preFlight != nil {
			if err := preFlight(args); err != nil {
				s.auditLog.log(name, req.Params.Arguments, false, err.Error())
				return errorResult(err.Error()), nil, nil
			}
		}

		if isExecutingDestructive(args) {
			if err := s.stepUp.authorize(ctx, name, destructiveTarget(args)); err != nil {
				msg := fmt.Sprintf(
					"jc blocked %s: local step-up gate (mcp.require_step_up_for_destructive) — %v. "+
						"This is a jc-side policy, not a JumpCloud requirement; %s",
					name, err, s.stepUp.remediation(err),
				)
				s.auditLog.log(name, req.Params.Arguments, false, msg)
				return errorResult(msg), nil, nil
			}
		}

		result, out, err := handler(ctx, req, args)

		toolFailed := err != nil || (result != nil && result.IsError)
		if err != nil {
			s.auditLog.log(name, req.Params.Arguments, false, err.Error())
		} else if result != nil && result.IsError {
			errMsg := "tool error"
			if len(result.Content) > 0 {
				if tc, ok := result.Content[0].(*mcp.TextContent); ok {
					errMsg = tc.Text
				}
			}
			s.auditLog.log(name, req.Params.Arguments, false, errMsg)
		} else {
			s.auditLog.log(name, req.Params.Arguments, true, "")
		}

		if !toolFailed && isExecutingDestructive(args) {
			if signErr := s.signer.sign(name, args); signErr != nil {
				fmt.Fprintf(os.Stderr, "jc: warning: failed to sign destructive-op manifest for %s: %v\n", name, signErr)
			}
		}

		return result, out, err
	}

	mcp.AddTool(s.mcpServer, tool, wrappedHandler)
	s.toolNames = append(s.toolNames, name)
}

// textResult creates a simple text result.
// maxResultBytes caps what any tool may return in one call.
//
// This is a session-integrity guard, not a politeness limit. An oversized
// response does not merely fail itself: observed 2026-08-28, a 174KB result
// poisoned the whole MCP session, and EVERY subsequent tool call carrying a
// real payload timed out afterwards. jc_ping kept answering throughout, which
// masked the cause and made one bad response look like several unrelated
// broken tools.
//
// So a call that would exceed this fails loudly and alone, which is strictly
// better than succeeding and breaking everything after it. The bound comes
// from that session: 51KB was fine, 174KB was fatal.
const maxResultBytes = 100 * 1024

// guardResultSize returns an error result when text is too large to return
// safely, and nil otherwise.
func guardResultSize(text string) *mcp.CallToolResult {
	if len(text) <= maxResultBytes {
		return nil
	}
	return errorResult(fmt.Sprintf(
		"result too large: %d bytes exceeds the %d byte limit. This call was refused rather than "+
			"returned, because an oversized response has been observed to break every later call in "+
			"the session rather than failing on its own. Narrow the request — add a filter, a search "+
			"term, or a smaller limit — and try again.",
		len(text), maxResultBytes))
}

func textResult(text string) *mcp.CallToolResult {
	if tooBig := guardResultSize(text); tooBig != nil {
		return tooBig
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}

func (s *Server) registerSaaSManagementTools() {
	addTypedTool(s, "saas_management_list", "List all JumpCloud SaaS Management applications. Returns objects with id, catalog_app_id, status, discovered_at.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			exprs, err := filter.ParseAll(args.Filter)
			if err != nil {
				return errorResult(fmt.Sprintf("parsing filters: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/saas-management/applications", api.V2ListOptions{
				Limit:  args.Limit,
				Sort:   args.Sort,
				Filter: filter.ToV2Queries(exprs),
			})
			if err != nil {
				return errorResult(fmt.Sprintf("listing SaaS applications: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "saas_management_get", "Get a single JumpCloud SaaS Management application by catalog app ID or hex ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/saas-management/applications/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting SaaS application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saas_management_create", "Create a new JumpCloud SaaS Management application.",
		func(ctx context.Context, req *mcp.CallToolRequest, args saasCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{"catalog_app_id": args.CatalogAppID}
			if args.Status != "" {
				body["status"] = args.Status
			}
			if args.AccessRestriction != "" {
				body["access_restriction"] = args.AccessRestriction
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "SaaS application", args.CatalogAppID, "", body)
			}
			data, err := client.Create(ctx, "/saas-management/applications", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating SaaS application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saas_management_update", "Update a JumpCloud SaaS Management application. Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args saasUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			body := map[string]any{}
			if args.Status != "" {
				body["status"] = args.Status
			}
			if args.AccessRestriction != "" {
				body["access_restriction"] = args.AccessRestriction
			}
			if len(body) == 0 {
				return errorResult("no fields to update"), nil, nil
			}
			if !args.Execute {
				effects := make([]string, 0, len(body))
				for k, v := range body {
					effects = append(effects, fmt.Sprintf("%s: %v", k, v))
				}
				return planResult("update", "SaaS application", args.Identifier, id, effects)
			}
			data, err := client.Update(ctx, "/saas-management/applications/"+id, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating SaaS application: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saas_management_delete", "Delete a JumpCloud SaaS Management application. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "SaaS application", args.Identifier, id, nil)
			}
			_, err = client.Delete(ctx, "/saas-management/applications/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting SaaS application: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("SaaS application %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "saas_management_accounts", "List accounts for a JumpCloud SaaS Management application.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, fmt.Sprintf("/saas-management/applications/%s/accounts", id), api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing SaaS accounts: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "saas_management_account_get", "Get a specific account for a JumpCloud SaaS Management application.",
		func(ctx context.Context, req *mcp.CallToolRequest, args saasAccountInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			appID, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, fmt.Sprintf("/saas-management/applications/%s/accounts/%s", appID, args.AccountID))
			if err != nil {
				return errorResult(fmt.Sprintf("getting SaaS account: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saas_management_account_delete", "Delete an account from a JumpCloud SaaS Management application. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args saasAccountDeleteInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			appID, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "SaaS account", args.AccountID, args.AccountID, nil)
			}
			_, err = client.Delete(ctx, fmt.Sprintf("/saas-management/applications/%s/accounts/%s", appID, args.AccountID))
			if err != nil {
				return errorResult(fmt.Sprintf("deleting SaaS account: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("SaaS account %q deleted successfully.", args.AccountID)), nil, nil
		},
	)

	addTypedTool(s, "saas_management_usage", "Get usage data for a JumpCloud SaaS Management application.",
		func(ctx context.Context, req *mcp.CallToolRequest, args saasUsageInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			appID, err := r.Resolve(ctx, args.Identifier, resolve.SaaSManagementConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			dayCount := args.DayCount
			if dayCount <= 0 {
				dayCount = 30
			}
			result, err := client.ListAll(ctx, fmt.Sprintf("/saas-management/applications/%s/usage?day_count=%d", appID, dayCount), api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("getting SaaS usage: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "saas_management_licenses", "List all JumpCloud SaaS Management application licenses.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/saas-management/application-licenses", api.V2ListOptions{
				Limit: args.Limit,
			})
			if err != nil {
				return errorResult(fmt.Sprintf("listing SaaS licenses: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "saas_management_catalog_get", "Get a SaaS application catalog entry by catalog app ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args saasCatalogInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/saas-management/application-catalog/"+args.CatalogAppID)
			if err != nil {
				return errorResult(fmt.Sprintf("getting SaaS catalog entry: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)
}

func (s *Server) registerAccessRequestsTools() {
	addTypedTool(s, "access_requests_find", "Find the access requests (temporary elevated device privileges, e.g. sudo or local admin on a device) that one user has for one device in one state. JumpCloud cannot LIST access requests; this lookup and get-by-access-id are the only reads. All three inputs are required. The user and device are fetched by id first, so a wrong or swapped id errors; the API does not check the state, so an empty result may mean a state value it does not use: the state values are unverified (candidates: "+strings.Join(accessreq.CandidateStates, ", ")+"). Returns {data, returned}, with a note when empty.",
		func(ctx context.Context, req *mcp.CallToolRequest, args accessRequestFindInput) (*mcp.CallToolResult, any, error) {
			v1client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V1 API client: %v", err)), nil, nil
			}
			userID, err := resolve.NewResolver(v1client).Resolve(ctx, args.User, resolve.UserConfig)
			if err != nil {
				return errorResult(fmt.Sprintf("resolving user: %v", err)), nil, nil
			}
			deviceID, err := resolve.NewResolver(v1client).Resolve(ctx, args.Device, resolve.DeviceConfig)
			if err != nil {
				return errorResult(fmt.Sprintf("resolving device: %v", err)), nil, nil
			}
			if err := accessreq.Confirm(ctx, v1client, userID, deviceID); err != nil {
				return errorResult(err.Error()), nil, nil
			}
			path, err := accessreq.FindPath(userID, deviceID, args.State)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			raw, err := client.Get(ctx, path)
			if err != nil {
				return errorResult(fmt.Sprintf("finding access requests: %v", err)), nil, nil
			}
			rows, err := accessreq.ParseFind(raw)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if len(rows) > 0 {
				return rawListPage(rows)
			}
			res, jerr := jsonResult(map[string]any{"data": rows, "returned": 0, "note": accessreq.Unverified})
			if jerr != nil {
				return errorResult(jerr.Error()), nil, nil
			}
			return res, nil, nil
		},
	)

	addTypedTool(s, "access_requests_get", "Get a single JumpCloud access request by its access ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/accessrequests/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting access request: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "access_requests_create", "Create a JumpCloud access request for temporary elevated device privileges.",
		func(ctx context.Context, req *mcp.CallToolRequest, args accessRequestCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			v1client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V1 API client: %v", err)), nil, nil
			}
			userR := resolve.NewResolver(v1client)
			userID, err := userR.Resolve(ctx, args.User, resolve.UserConfig)
			if err != nil {
				return errorResult(fmt.Sprintf("resolving user: %v", err)), nil, nil
			}
			deviceR := resolve.NewResolver(v1client)
			deviceID, err := deviceR.Resolve(ctx, args.Device, resolve.DeviceConfig)
			if err != nil {
				return errorResult(fmt.Sprintf("resolving device: %v", err)), nil, nil
			}
			body := map[string]any{
				"requestorId":  userID,
				"resourceId":   deviceID,
				"resourceType": "device",
				"expiry":       args.Expiry,
			}
			if args.Remarks != "" {
				body["remarks"] = args.Remarks
			}
			if args.Sudo || args.SudoNoPasswd {
				body["additionalAttributes"] = map[string]any{
					"sudo": map[string]any{
						"enabled":         args.Sudo || args.SudoNoPasswd,
						"withoutPassword": args.SudoNoPasswd,
					},
				}
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating V2 API client: %v", err)), nil, nil
			}
			if !args.Execute {
				return planResult("create", "access request", args.User, "", body)
			}
			data, err := client.Create(ctx, "/accessrequests", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating access request: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "access_requests_update", "Update a JumpCloud access request (e.g. extend expiry). Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args accessRequestUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{}
			if args.Expiry != "" {
				body["expiry"] = args.Expiry
			}
			if args.Remarks != "" {
				body["remarks"] = args.Remarks
			}
			if len(body) == 0 {
				return errorResult("no fields to update"), nil, nil
			}
			if !args.Execute {
				effects := make([]string, 0, len(body))
				for k, v := range body {
					effects = append(effects, fmt.Sprintf("%s: %v", k, v))
				}
				return planResult("update", "access request", args.Identifier, args.Identifier, effects)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Update(ctx, "/accessrequests/"+args.Identifier, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating access request: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "access_requests_revoke", "Revoke a JumpCloud access request, removing temporary elevated privileges. Set execute=true to revoke; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args accessRequestRevokeInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			if !args.Execute {
				return planResult("revoke", "access request", args.Identifier, args.Identifier, []string{"Remove temporary elevated privileges"})
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			_, err = client.Create(ctx, "/accessrequests/"+args.Identifier+"/revoke", map[string]any{})
			if err != nil {
				return errorResult(fmt.Sprintf("revoking access request: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Access request %q revoked successfully.", args.Identifier)), nil, nil
		},
	)
}

func (s *Server) registerCustomEmailTools() {
	addTypedTool(s, "custom_emails_templates", "List available custom email template definitions from JumpCloud.",
		func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			result, err := client.ListAll(ctx, "/customemail/templates", api.V2ListOptions{})
			if err != nil {
				return errorResult(fmt.Sprintf("listing custom email templates: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "custom_emails_get", "Get custom email configuration for a specific email type.",
		func(ctx context.Context, req *mcp.CallToolRequest, args customEmailTypeInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/customemails/"+args.EmailType)
			if err != nil {
				return errorResult(fmt.Sprintf("getting custom email config: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "custom_emails_create", "Create a custom email template so JumpCloud sends your own wording in place of its built-in text for one notification type — a user invitation, a password reset, a device enrolment prompt. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args customEmailCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{
				"subject": args.Subject,
			}
			if args.Title != "" {
				body["title"] = args.Title
			}
			if args.Body != "" {
				body["body"] = args.Body
			}
			if args.Header != "" {
				body["header"] = args.Header
			}
			if args.Button != "" {
				body["button"] = args.Button
			}
			if !args.Execute {
				return planResult("create", "custom email", args.EmailType, "", body)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, "/customemails/"+args.EmailType, body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating custom email: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "custom_emails_update", "Update a custom email configuration. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args customEmailUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			body := map[string]any{}
			if args.Subject != "" {
				body["subject"] = args.Subject
			}
			if args.Title != "" {
				body["title"] = args.Title
			}
			if args.Body != "" {
				body["body"] = args.Body
			}
			if args.Header != "" {
				body["header"] = args.Header
			}
			if args.Button != "" {
				body["button"] = args.Button
			}
			if !args.Execute {
				return planResult("update", "custom email", args.EmailType, args.EmailType, body)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Update(ctx, "/customemails/"+args.EmailType, body)
			if err != nil {
				return errorResult(fmt.Sprintf("updating custom email: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "custom_emails_delete", "Get rid of a custom email template: discard a customised email override, so that notification falls back to JumpCloud's built-in text. Messages keep going out; only your replacement wording is dropped. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args customEmailDeleteInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "custom email", args.EmailType, args.EmailType, nil)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			_, err = client.Delete(ctx, "/customemails/"+args.EmailType)
			if err != nil {
				return errorResult(fmt.Sprintf("deleting custom email: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Custom email %q deleted successfully.", args.EmailType)), nil, nil
		},
	)
}

func (s *Server) registerAppTemplateTools() {
	addTypedTool(s, "app_templates_list", "List available JumpCloud application templates. Returns templates with _id, name, displayName, displayLabel, active.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV1ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			result, err := client.ListAll(ctx, "/application-templates", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing application templates: %v", err)), nil, nil
			}
			return rawListResult(result.Data, result.TotalCount)
		},
	)

	addTypedTool(s, "app_templates_get", "Get a single JumpCloud application template by ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV1ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/application-templates/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting application template: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	// --- Saved views (console list column/filter/sort presets, V2) ---

	addTypedTool(s, "saved_views_list", "List all JumpCloud saved views (saved column/filter/sort presets for console lists). Returns objects with id, name, source, shared, isDefault. Use source to show only one list's views.",
		func(ctx context.Context, req *mcp.CallToolRequest, args savedViewListInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(listInput{Limit: args.Limit, Sort: args.Sort, Filter: args.Filter})
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "views" // GET /saved-views wraps the array in {views}
			if args.Source != "" {
				sourceExprs, perr := filter.ParseAll([]string{"source=" + args.Source})
				if perr != nil {
					return errorResult(perr.Error()), nil, nil
				}
				opts.Filter = append(opts.Filter, filter.ToV2Queries(sourceExprs)...)
			}
			result, err := client.ListAll(ctx, "/saved-views", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing saved views: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "saved_views_get", "Get a single JumpCloud saved view by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SavedViewConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			obj, err := fetchSavedViewMCP(ctx, client, id)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := json.Marshal(obj)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saved_views_create", "Create a JumpCloud saved view. name and source are required; source names which console list the view belongs to (e.g. devices, users, user_groups, systems, policies).",
		func(ctx context.Context, req *mcp.CallToolRequest, args savedViewCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			cols := splitCSV(args.Columns)
			body, err := savedview.CreateBody(args.Name, args.Source, cols, args.Sort, args.Shared, args.IsDefault)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("create", "saved view", args.Name, "", map[string]string{"source": args.Source})
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, "/saved-views", body)
			if err != nil {
				return errorResult(fmt.Sprintf("creating saved view: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saved_views_update", "Update a JumpCloud saved view (read-modify-write; PUT is a full-object replace). Set execute=true to apply changes; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args savedViewUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SavedViewConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			obj, err := fetchSavedViewMCP(ctx, client, id)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			changes := map[string]string{}
			if args.Name != "" {
				obj["name"] = args.Name
				changes["name"] = args.Name
			}
			if args.Columns != "" {
				cols := splitCSV(args.Columns)
				obj["columns"] = cols
				changes["columns"] = strings.Join(cols, ", ")
			}
			if args.Sort != "" {
				config, _ := obj["configuration"].(map[string]any)
				if config == nil {
					config = map[string]any{}
				}
				config["sort"] = args.Sort
				obj["configuration"] = config
				changes["sort"] = args.Sort
			}
			if args.Shared != nil {
				obj["shared"] = *args.Shared
				changes["shared"] = fmt.Sprintf("%t", *args.Shared)
			}
			if len(changes) == 0 {
				return errorResult("no fields to update — provide at least one of name, columns, sort, shared"), nil, nil
			}
			if !args.Execute {
				return planResult("update", "saved view", args.Identifier, id, changes)
			}
			savedview.StripServerManaged(obj)
			data, err := client.Update(ctx, "/saved-views/"+id, savedview.PutBody(obj))
			if err != nil {
				return errorResult(fmt.Sprintf("updating saved view: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "saved_views_delete", "Delete a JumpCloud saved view. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.SavedViewConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "saved view", args.Identifier, id, nil)
			}
			if _, err := client.Delete(ctx, "/saved-views/"+id); err != nil {
				return errorResult(fmt.Sprintf("deleting saved view: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Saved view %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	// --- Service accounts (API credentials for automation, V2) ---

	addTypedTool(s, "service_accounts_list", "List all JumpCloud service accounts (non-human identities that authenticate to the API via an API key or OAuth client secret, scoped by a role). Returns objects with objectId, name, roleName, status, expiresAt.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "results" // GET /service-accounts wraps in {results}
			result, err := client.ListAll(ctx, "/service-accounts", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing service accounts: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "service_accounts_get", "Get a single JumpCloud service account by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ServiceAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/service-accounts/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting service account: %v", err)), nil, nil
			}
			return textResult(string(serviceaccount.Unwrap(data, "serviceAccount"))), nil, nil
		},
	)

	addTypedTool(s, "service_accounts_create", "Create a JumpCloud service account. Returns the freshly minted credential (API key or client secret) exactly ONCE — capture it. Set execute=true to create; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args serviceAccountCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			lifetime := args.Lifetime
			if lifetime == "" {
				lifetime = "90 Days"
			}
			authConfig, err := serviceaccount.BuildAuthConfig(args.AuthType, lifetime)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("create", "service account", args.Name, "", map[string]string{
					"role": args.Role, "auth-type": args.AuthType, "lifetime": lifetime, "note": "mints a credential (shown once)",
				})
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			roleID, err := r.Resolve(ctx, args.Role, resolve.RoleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Create(ctx, "/service-accounts", serviceaccount.CreateBody(args.Name, roleID, authConfig))
			if err != nil {
				return errorResult(fmt.Sprintf("creating service account: %v", err)), nil, nil
			}
			return textResult(string(serviceaccount.Unwrap(data, "serviceAccount"))), nil, nil
		},
	)

	addTypedTool(s, "service_accounts_delete", "Delete a JumpCloud service account, revoking all of its credentials immediately. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ServiceAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "service account", args.Identifier, id, nil)
			}
			if _, err := client.Delete(ctx, "/service-accounts/"+id); err != nil {
				return errorResult(fmt.Sprintf("deleting service account: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Service account %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "service_accounts_rotate", "Add a new credential (API key or client secret) to a service account; returns it ONCE. The old credential keeps working until revoked. Set execute=true to rotate; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args serviceAccountRotateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			lifetime := args.Lifetime
			if lifetime == "" {
				lifetime = "90 Days"
			}
			authConfig, err := serviceaccount.BuildAuthConfig(args.AuthType, lifetime)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ServiceAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("rotate credential", "service account", args.Identifier, id, map[string]string{
					"auth-type": args.AuthType, "lifetime": lifetime, "note": "mints a new credential; old one works until revoked",
				})
			}
			data, err := client.Create(ctx, "/service-accounts/"+id+"/auth-config", authConfig)
			if err != nil {
				return errorResult(fmt.Sprintf("rotating credential: %v", err)), nil, nil
			}
			return textResult(string(serviceaccount.Unwrap(data, "authConfig"))), nil, nil
		},
	)

	addTypedTool(s, "service_accounts_revoke", "Revoke one credential (auth-config) of a service account, invalidating it immediately. Find auth-config ids in the account's authConfigList. Set execute=true to revoke; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args serviceAccountRevokeInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.ServiceAccountConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("revoke credential", "service account", args.Identifier, id, map[string]string{"auth_config_id": args.AuthConfigID})
			}
			if _, err := client.Delete(ctx, "/service-accounts/"+id+"/auth-config/"+args.AuthConfigID); err != nil {
				return errorResult(fmt.Sprintf("revoking credential: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Credential %s revoked.", args.AuthConfigID)), nil, nil
		},
	)

	// --- Roles (RBAC scopes for admins and service accounts, V2) ---

	addTypedTool(s, "roles_list", "List all JumpCloud roles (named sets of API scopes). Returns objects with id, name, description.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "results" // GET /roles wraps in {results}
			result, err := client.ListAll(ctx, "/roles", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing roles: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "roles_get", "Get one JumpCloud administrator role by name or ID, including its full scope list — the API permissions it grants. This is what decides whether an unattended workflow or service account can call a given endpoint.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.RoleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/roles/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting role: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "roles_create", "Create a JumpCloud role. name and scopes (comma-separated API scopes) are required. Set execute=true to create; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args roleCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			scopeList := role.SplitScopes(args.Scopes)
			if len(scopeList) == 0 {
				return errorResult("scopes must list at least one scope"), nil, nil
			}
			if !args.Execute {
				return planResult("create", "role", args.Name, "", map[string]string{"scopes": strings.Join(scopeList, ", ")})
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, "/roles", role.CreateBody(args.Name, scopeList, args.Description))
			if err != nil {
				return errorResult(fmt.Sprintf("creating role: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "roles_update", "Update a JumpCloud role (read-modify-write; PUT is a full-object replace). Provide only the fields to change. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args roleUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.RoleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			current, err := client.Get(ctx, "/roles/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("fetching role: %v", err)), nil, nil
			}
			var obj map[string]any
			if err := json.Unmarshal(current, &obj); err != nil {
				return errorResult(fmt.Sprintf("parsing current role: %v", err)), nil, nil
			}
			changes := map[string]string{}
			if args.Name != "" {
				obj["name"] = args.Name
				changes["name"] = args.Name
			}
			if args.Scopes != "" {
				scopeList := role.SplitScopes(args.Scopes)
				if len(scopeList) == 0 {
					return errorResult("scopes must list at least one scope"), nil, nil
				}
				obj["scopes"] = scopeList
				changes["scopes"] = strings.Join(scopeList, ", ")
			}
			if args.Description != "" {
				obj["description"] = args.Description
				changes["description"] = args.Description
			}
			if len(changes) == 0 {
				return errorResult("no fields to update — provide at least one of name, scopes, description"), nil, nil
			}
			if !args.Execute {
				return planResult("update", "role", args.Identifier, id, changes)
			}
			role.StripServerManaged(obj)
			data, err := client.Update(ctx, "/roles/"+id, obj)
			if err != nil {
				return errorResult(fmt.Sprintf("updating role: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "roles_delete", "Delete a JumpCloud role. Admins or service accounts using it lose their scopes. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.RoleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "role", args.Identifier, id, nil)
			}
			if _, err := client.Delete(ctx, "/roles/"+id); err != nil {
				return errorResult(fmt.Sprintf("deleting role: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Role %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	// --- Notification channels (alert delivery targets, V2) ---

	addTypedTool(s, "notification_channels_list", "List all JumpCloud notification channels (webhook/email/slack delivery targets for alerts). Returns objects with objectId, name, type, enabled, description.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "channels" // GET /notifications/channels wraps in {channels}
			result, err := client.ListAll(ctx, "/notifications/channels", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing notification channels: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "notification_channels_get", "Get a single JumpCloud notification channel by name or ID.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.NotificationChannelConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/notifications/channels/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting notification channel: %v", err)), nil, nil
			}
			return textResult(string(notification.Unwrap(data))), nil, nil
		},
	)

	addTypedTool(s, "notification_channels_create", "Create a JumpCloud notification channel. type is webhook, email, or slack. For webhook, pass url. For email/slack, pass config_json (the raw \"config\" object). Set execute=true to create; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args notificationChannelCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			apiType, err := notification.NormalizeType(args.Type)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			config, err := notificationConfigFromArgs(args, apiType)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("create", "notification channel", args.Name, "", map[string]string{"type": args.Type})
			}
			channel := map[string]any{"name": args.Name, "type": apiType, "enabled": args.Enabled, "config": config}
			if args.Description != "" {
				channel["description"] = args.Description
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, "/notifications/channels", notification.Body(channel))
			if err != nil {
				return errorResult(fmt.Sprintf("creating notification channel: %v", err)), nil, nil
			}
			return textResult(string(notification.Unwrap(data))), nil, nil
		},
	)

	addTypedTool(s, "notification_channels_update", "Update a JumpCloud notification channel (read-modify-write; the PATCH endpoint rejects a sparse body). Provide only the fields to change. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args notificationChannelUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.NotificationChannelConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			current, err := client.Get(ctx, "/notifications/channels/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("fetching channel: %v", err)), nil, nil
			}
			var obj map[string]any
			if err := json.Unmarshal(notification.Unwrap(current), &obj); err != nil {
				return errorResult(fmt.Sprintf("parsing current channel: %v", err)), nil, nil
			}
			changes := map[string]string{}
			if args.Name != "" {
				obj["name"] = args.Name
				changes["name"] = args.Name
			}
			if args.Description != "" {
				obj["description"] = args.Description
				changes["description"] = args.Description
			}
			if args.Enabled != nil {
				obj["enabled"] = *args.Enabled
				changes["enabled"] = fmt.Sprintf("%t", *args.Enabled)
			}
			if args.URL != "" {
				wh := map[string]any{}
				if cfg, ok := obj["config"].(map[string]any); ok {
					if existing, ok := cfg["webhook"].(map[string]any); ok {
						wh = existing
					}
				}
				wh["url"] = args.URL
				obj["config"] = map[string]any{"webhook": wh}
				changes["url"] = args.URL
			}
			if len(changes) == 0 {
				return errorResult("no fields to update — provide at least one of name, description, enabled, url"), nil, nil
			}
			if !args.Execute {
				return planResult("update", "notification channel", args.Identifier, id, changes)
			}
			notification.StripServerManaged(obj)
			data, err := client.Patch(ctx, "/notifications/channels/"+id, notification.Body(obj))
			if err != nil {
				return errorResult(fmt.Sprintf("updating notification channel: %v", err)), nil, nil
			}
			return textResult(string(notification.Unwrap(data))), nil, nil
		},
	)

	addTypedTool(s, "notification_channels_delete", "Delete a JumpCloud notification channel. Alerts routed to it stop being delivered. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.NotificationChannelConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "notification channel", args.Identifier, id, nil)
			}
			if _, err := client.Delete(ctx, "/notifications/channels/"+id); err != nil {
				return errorResult(fmt.Sprintf("deleting notification channel: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Notification channel %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	// --- Alerts (Monitoring & Alerting triage, V2) ---

	addTypedTool(s, "alerts_list", "List JumpCloud alerts (raised by health-monitoring rules against devices, users, etc.). Returns objects with objectId, title, severity, status, sourceName, lastOccurredAt.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "alerts" // GET /alerts wraps in {alerts}
			result, err := client.ListAll(ctx, "/alerts", opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing alerts: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "alerts_get", "Get a single JumpCloud alert by objectId or title.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AlertConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, "/alerts/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting alert: %v", err)), nil, nil
			}
			return textResult(string(alert.Unwrap(data, "alert"))), nil, nil
		},
	)

	addTypedTool(s, "alerts_stats", "Get counts of JumpCloud alerts by state and severity — how many are open, acknowledged or resolved. A dashboard summary rather than the alerts themselves; list the alerts themselves for the individual records.",
		func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, "/alerts-stats")
			if err != nil {
				return errorResult(fmt.Sprintf("getting alert stats: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "alerts_occurrences", "List the occurrences of a JumpCloud alert (by objectId or title).",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			return alertsSubList(ctx, args.Identifier, "/occurrences", "alertOccurrences")
		},
	)

	addTypedTool(s, "alerts_notes", "List the triage notes on a JumpCloud alert (by objectId or title).",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			return alertsSubList(ctx, args.Identifier, "/notes", "notes")
		},
	)

	addTypedTool(s, "alerts_add_note", "Add a triage note to a JumpCloud alert. Notes are permanent (no delete-note endpoint). Set execute=true to add; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args alertNoteInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AlertConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("add note", "alert", args.Identifier, id, map[string]string{"note": args.Note})
			}
			data, err := client.Create(ctx, "/alerts/"+id+"/notes", alert.NoteBody(args.Note))
			if err != nil {
				return errorResult(fmt.Sprintf("adding note: %v", err)), nil, nil
			}
			return textResult(string(alert.Unwrap(data, "note"))), nil, nil
		},
	)

	addTypedTool(s, "alerts_status", "Change a JumpCloud alert's status (open, acknowledged, or resolved). Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args alertStatusInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			apiStatus, err := alert.NormalizeStatus(args.Status)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AlertConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("set status", "alert", args.Identifier, id, map[string]string{"status": args.Status})
			}
			data, err := client.Create(ctx, "/alerts/"+id+"/status", alert.StatusBody(apiStatus, args.Remark))
			if err != nil {
				return errorResult(fmt.Sprintf("setting alert status: %v", err)), nil, nil
			}
			return textResult(string(alert.Unwrap(data, "alert"))), nil, nil
		},
	)

	addTypedTool(s, "alerts_delete", "Delete a JumpCloud alert (and its occurrence history). Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.AlertConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "alert", args.Identifier, id, nil)
			}
			if _, err := client.Delete(ctx, "/alerts/"+id); err != nil {
				return errorResult(fmt.Sprintf("deleting alert: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Alert %q deleted successfully.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "alerts_bulk_delete", "Delete many JumpCloud alerts matching a filter, in one request. At least one filter field is required (an empty filter is refused — it would match every alert). Set execute=true to delete; otherwise returns a plan. Returns affectedCount.",
		func(ctx context.Context, req *mcp.CallToolRequest, args alertsBulkInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			in := args.filterInput()
			if in.IsEmpty() {
				return errorResult("refusing to bulk-delete with no filter (it would match every alert); pass at least one filter field"), nil, nil
			}
			if !args.Execute {
				return planResult("bulk delete", "alerts", "matching filter", "", args.planDetails())
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			raw, err := client.Create(ctx, "/alerts/bulk-delete", alert.BulkDeleteBody(in, args.ExcludeIDs))
			if err != nil {
				return errorResult(fmt.Sprintf("bulk-deleting alerts: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("%d alert(s) deleted.", alert.AffectedCount(raw))), nil, nil
		},
	)

	addTypedTool(s, "alerts_bulk_update", "Change the status of many JumpCloud alerts matching a filter, in one request. At least one filter field is required (an empty filter is refused). set_status is open, acknowledged, or resolved. Set execute=true to apply; otherwise returns a plan. Returns affectedCount.",
		func(ctx context.Context, req *mcp.CallToolRequest, args alertsBulkUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			in := args.filterInput()
			if in.IsEmpty() {
				return errorResult("refusing to bulk-update with no filter (it would match every alert); pass at least one filter field"), nil, nil
			}
			body, err := alert.BulkUpdateBody(in, args.SetStatus, args.Remark, args.ExcludeIDs)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				d := args.planDetails()
				d["set_status"] = args.SetStatus
				return planResult("bulk update", "alerts", "matching filter", "", d)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			raw, err := client.Create(ctx, "/alerts/bulk-update", body)
			if err != nil {
				return errorResult(fmt.Sprintf("bulk-updating alerts: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("%d alert(s) updated.", alert.AffectedCount(raw))), nil, nil
		},
	)

	// Health-monitoring rules — the definitions that raise alerts.
	addTypedTool(s, "health_rules_list", "List JumpCloud health-monitoring rules (the definitions that raise alerts). Returns objects with objectId, name, category, severity, status, ruleType.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "rules" // GET /healthmonitoring/rules wraps in {rules}
			result, err := client.ListAll(ctx, healthrule.RulesEndpoint, opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing health-monitoring rules: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "health_rules_get", "Get a single JumpCloud health-monitoring rule by objectId or name.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.HealthRuleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, healthrule.RulesEndpoint+"/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting health-monitoring rule: %v", err)), nil, nil
			}
			return textResult(string(healthrule.Unwrap(data, "rule"))), nil, nil
		},
	)

	addTypedTool(s, "health_rules_stats", "Get JumpCloud health-monitoring rule statistics.",
		func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Get(ctx, healthrule.StatsEndpoint)
			if err != nil {
				return errorResult(fmt.Sprintf("getting rule stats: %v", err)), nil, nil
			}
			return textResult(string(data)), nil, nil
		},
	)

	addTypedTool(s, "health_rule_templates_list", "List JumpCloud health-monitoring rule templates (read-only definitions that template-based rules derive from). Returns objects with objectId, name, category, type, description.",
		func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			opts, err := buildV2ListOptions(args)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			opts.ResponseKey = "templates" // GET /healthmonitoring/ruletemplates wraps in {templates}
			result, err := client.ListAll(ctx, healthrule.TemplatesEndpoint, opts)
			if err != nil {
				return errorResult(fmt.Sprintf("listing rule templates: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "health_rule_templates_get", "Get a single JumpCloud health-monitoring rule template by objectId or name.",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.HealthRuleTemplateConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			data, err := client.Get(ctx, healthrule.TemplatesEndpoint+"/"+id)
			if err != nil {
				return errorResult(fmt.Sprintf("getting rule template: %v", err)), nil, nil
			}
			return textResult(string(healthrule.Unwrap(data, "template"))), nil, nil
		},
	)

	addTypedTool(s, "health_rules_status", "Enable or disable a JumpCloud health-monitoring rule. A disabled rule stops raising new alerts. Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args healthRuleStatusInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			apiStatus, err := healthrule.NormalizeStatus(args.Status)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.HealthRuleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("set status", "health-monitoring rule", args.Identifier, id, map[string]string{"status": args.Status})
			}
			data, err := client.Patch(ctx, healthrule.RulesEndpoint+"/"+id+"/status", healthrule.StatusBody(apiStatus))
			if err != nil {
				return errorResult(fmt.Sprintf("setting rule status: %v", err)), nil, nil
			}
			return textResult(string(healthrule.Unwrap(data, "rule"))), nil, nil
		},
	)

	addTypedTool(s, "health_rules_create", "Create a JumpCloud health-monitoring rule from a raw rule object. The rule body is a large nested object (conditions, filters, notification channels, …), so it is supplied as rule_json rather than fields. Set execute=true to create; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args healthRuleCreateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			rule, err := healthrule.ParseRuleFile([]byte(args.RuleJSON))
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("create", "health-monitoring rule", healthRuleName(rule), "", nil)
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			data, err := client.Create(ctx, healthrule.RulesEndpoint, healthrule.RuleBody(rule))
			if err != nil {
				return errorResult(fmt.Sprintf("creating rule: %v", err)), nil, nil
			}
			return textResult(string(healthrule.Unwrap(data, "rule"))), nil, nil
		},
	)

	addTypedTool(s, "health_rules_update", "Update a JumpCloud health-monitoring rule from a raw rule object supplied as rule_json (a body read from the matching get operation round-trips). Set execute=true to apply; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args healthRuleUpdateInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			rule, err := healthrule.ParseRuleFile([]byte(args.RuleJSON))
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.HealthRuleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("update", "health-monitoring rule", args.Identifier, id, nil)
			}
			data, err := client.Patch(ctx, healthrule.RulesEndpoint+"/"+id, healthrule.RuleBody(rule))
			if err != nil {
				return errorResult(fmt.Sprintf("updating rule: %v", err)), nil, nil
			}
			return textResult(string(healthrule.Unwrap(data, "rule"))), nil, nil
		},
	)

	addTypedTool(s, "health_rules_delete", "Delete a JumpCloud health-monitoring rule. Existing alerts it raised are unaffected. Set execute=true to delete; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			r := resolve.NewV2Resolver(client)
			id, err := r.Resolve(ctx, args.Identifier, resolve.HealthRuleConfig)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("delete", "health-monitoring rule", args.Identifier, id, nil)
			}
			if _, err := client.Delete(ctx, healthrule.RulesEndpoint+"/"+id); err != nil {
				return errorResult(fmt.Sprintf("deleting rule: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Health-monitoring rule %q deleted successfully.", args.Identifier)), nil, nil
		},
	)
}

// registerSearchTools adds the v1 resource-index search tools (systems, users,
// commands, command-results), sharing internal/search with the CLI.
func (s *Server) registerSearchTools() {
	for _, name := range search.ResourceNames() {
		r := search.Resources[name]
		addTypedTool(s, "search_"+strings.ReplaceAll(r.Name, "-", "_"),
			fmt.Sprintf("Search JumpCloud %s (v1 %s). A bare term matches %v; use filter for structured matching, "+
				"or omit the term to match all. Returns matching records, with `returned` counting this page and "+
				"`total` how many matched. Field sets vary BETWEEN RECORDS of one response, because the API omits "+
				"empty values per record — do not infer a schema from the first record.",
				r.Name, r.Endpoint, r.SearchFields),
			func(ctx context.Context, req *mcp.CallToolRequest, args searchResourceInput) (*mcp.CallToolResult, any, error) {
				client, err := newV1ClientFunc()
				if err != nil {
					return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
				}
				body := r.Body(args.Term, args.SearchFields, args.Filter)
				result, err := client.Search(ctx, r.Endpoint, body, api.SearchOptions{Limit: args.Limit, Sort: args.Sort})
				if err != nil {
					return errorResult(fmt.Sprintf("searching %s: %v", r.Name, err)), nil, nil
				}
				return rawListResult(result.Data, result.TotalCount)
			},
		)
	}
}

type searchResourceInput struct {
	Term         string   `json:"term,omitempty" jsonschema:"Keyword to match across the resource's default search fields. Omit to match all (bounded by filter)."`
	Filter       []string `json:"filter,omitempty" jsonschema:"Structured V1 filter expressions, e.g. 'activated=true'"`
	SearchFields []string `json:"search_fields,omitempty" jsonschema:"Fields the term matches against (overrides the resource default)"`
	Limit        int      `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
	Sort         string   `json:"sort,omitempty" jsonschema:"Field to sort by. Prefix with - for descending"`
}

// registerReportTools adds the read-only Reports tools (per family list/get,
// plus scheduled run history), sharing internal/report with the CLI.
func (s *Server) registerReportTools() {
	for _, name := range report.FamilyNames() {
		f := report.Families[name]
		addTypedTool(s, "reports_"+f.Name+"_list",
			fmt.Sprintf("List JumpCloud %s reports (GET %s). Returns report records.", f.Name, f.ListEndpoint),
			func(ctx context.Context, req *mcp.CallToolRequest, args listInput) (*mcp.CallToolResult, any, error) {
				client, err := newV2ClientFunc()
				if err != nil {
					return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
				}
				opts, err := buildV2ListOptions(args)
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				opts.ResponseKey = f.ListKey
				result, err := client.ListAll(ctx, f.ListEndpoint, opts)
				if err != nil {
					return errorResult(fmt.Sprintf("listing %s reports: %v", f.Name, err)), nil, nil
				}
				return rawListPage(result.Data)
			},
		)
		addTypedTool(s, "reports_"+f.Name+"_get",
			fmt.Sprintf("Get a single JumpCloud %s report by id or name (GET %s/{id}).", f.Name, f.ListEndpoint),
			func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
				client, err := newV2ClientFunc()
				if err != nil {
					return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
				}
				r := resolve.NewV2Resolver(client)
				id, err := r.Resolve(ctx, args.Identifier, resolve.ResourceConfig{
					CacheKey:     "reports-" + f.Name,
					ListEndpoint: f.ListEndpoint,
					NameField:    f.NameField,
					IDField:      f.IDField,
					ResponseKey:  f.ListKey,
				})
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				raw, err := client.Get(ctx, f.ListEndpoint+"/"+id)
				if err != nil {
					return errorResult(fmt.Sprintf("getting %s report: %v", f.Name, err)), nil, nil
				}
				return textResult(string(report.Unwrap(raw, f.GetKey))), nil, nil
			},
		)
	}

	// Write tools for the writable families (custom, builder, scheduled).
	for _, name := range report.FamilyNames() {
		f := report.Families[name]
		if !f.Writable {
			continue
		}
		addTypedTool(s, "reports_"+f.Name+"_create",
			fmt.Sprintf("Create a JumpCloud %s report from a raw report object (report_json — a bare object or {\"%s\": …}). Set execute=true to create; otherwise returns a plan.", f.Name, f.GetKey),
			func(ctx context.Context, req *mcp.CallToolRequest, args reportWriteInput) (*mcp.CallToolResult, any, error) {
				if s.readOnly {
					return errorResult("server is in read-only mode"), nil, nil
				}
				obj, err := f.ParseReportFile([]byte(args.ReportJSON))
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				if !args.Execute {
					return planResult("create", f.Name+" report", "new", "", nil)
				}
				client, err := newV2ClientFunc()
				if err != nil {
					return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
				}
				raw, err := client.Create(ctx, f.ListEndpoint, f.WrapBody(obj))
				if err != nil {
					return errorResult(fmt.Sprintf("creating %s report: %v", f.Name, err)), nil, nil
				}
				return textResult(string(report.Unwrap(raw, f.GetKey))), nil, nil
			},
		)
		addTypedTool(s, "reports_"+f.Name+"_update",
			fmt.Sprintf("Update a JumpCloud %s report (report_json — a bare object or {\"%s\": …}; a body from the get tool round-trips). Set execute=true to apply; otherwise returns a plan.", f.Name, f.GetKey),
			func(ctx context.Context, req *mcp.CallToolRequest, args reportUpdateInput) (*mcp.CallToolResult, any, error) {
				if s.readOnly {
					return errorResult("server is in read-only mode"), nil, nil
				}
				obj, err := f.ParseReportFile([]byte(args.ReportJSON))
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				client, err := newV2ClientFunc()
				if err != nil {
					return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
				}
				id, err := resolveReportID(ctx, client, f, args.Identifier)
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				if !args.Execute {
					return planResult("update", f.Name+" report", args.Identifier, id, nil)
				}
				raw, err := client.Update(ctx, f.ListEndpoint+"/"+id, f.WrapBody(obj))
				if err != nil {
					return errorResult(fmt.Sprintf("updating %s report: %v", f.Name, err)), nil, nil
				}
				return textResult(string(report.Unwrap(raw, f.GetKey))), nil, nil
			},
		)
		addTypedTool(s, "reports_"+f.Name+"_delete",
			fmt.Sprintf("Delete a JumpCloud %s report by id or name. Set execute=true to delete; otherwise returns a plan.", f.Name),
			func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
				if s.readOnly {
					return errorResult("server is in read-only mode"), nil, nil
				}
				client, err := newV2ClientFunc()
				if err != nil {
					return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
				}
				id, err := resolveReportID(ctx, client, f, args.Identifier)
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				if !args.Execute {
					return planResult("delete", f.Name+" report", args.Identifier, id, nil)
				}
				if _, err := client.Delete(ctx, f.ListEndpoint+"/"+id); err != nil {
					return errorResult(fmt.Sprintf("deleting %s report: %v", f.Name, err)), nil, nil
				}
				return textResult(fmt.Sprintf("%s report %q deleted successfully.", f.Name, args.Identifier)), nil, nil
			},
		)
	}

	addTypedTool(s, "reports_scheduled_trigger", "Run a JumpCloud scheduled report now (\"Run Now\"). This generates a run and EMAILS the report's recipients. Set execute=true to trigger; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args destructiveInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			f := report.Families["scheduled"]
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			id, err := resolveReportID(ctx, client, f, args.Identifier)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			if !args.Execute {
				return planResult("trigger (emails recipients)", "scheduled report", args.Identifier, id, nil)
			}
			if _, err := client.Create(ctx, f.ListEndpoint+"/"+id+"/trigger", map[string]any{}); err != nil {
				return errorResult(fmt.Sprintf("triggering scheduled report: %v", err)), nil, nil
			}
			return textResult(fmt.Sprintf("Scheduled report %q triggered.", args.Identifier)), nil, nil
		},
	)

	addTypedTool(s, "reports_export", "Export a JumpCloud report to a downloadable file, returning a presigned downloadUrl. Provide the searchRequest via from_template (a built-in template id/name) or search_request_json. Set execute=true to export; otherwise returns a plan.",
		func(ctx context.Context, req *mcp.CallToolRequest, args reportExportInput) (*mcp.CallToolResult, any, error) {
			if s.readOnly {
				return errorResult("server is in read-only mode"), nil, nil
			}
			if args.ReportName == "" {
				return errorResult("report_name is required"), nil, nil
			}
			if (args.FromTemplate == "") == (args.SearchRequestJSON == "") {
				return errorResult("provide exactly one of from_template or search_request_json"), nil, nil
			}
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			var searchRequest json.RawMessage
			if args.FromTemplate != "" {
				tf := report.Families["templates"]
				id, err := resolveReportID(ctx, client, tf, args.FromTemplate)
				if err != nil {
					return errorResult(err.Error()), nil, nil
				}
				raw, err := client.Get(ctx, tf.ListEndpoint+"/"+id)
				if err != nil {
					return errorResult(fmt.Sprintf("getting template: %v", err)), nil, nil
				}
				var tw struct {
					SearchRequest json.RawMessage `json:"searchRequest"`
				}
				if json.Unmarshal(report.Unwrap(raw, tf.GetKey), &tw); len(tw.SearchRequest) == 0 {
					return errorResult("template has no searchRequest"), nil, nil
				}
				searchRequest = tw.SearchRequest
			} else {
				searchRequest = json.RawMessage(args.SearchRequestJSON)
			}
			if !args.Execute {
				return planResult("export", "report", args.ReportName, "", map[string]string{"notify_by_email": fmt.Sprintf("%v", args.NotifyByEmail)})
			}
			raw, err := client.Create(ctx, "/reports/export", report.ExportBody(args.ReportName, args.ExportType, args.NotifyByEmail, searchRequest))
			if err != nil {
				return errorResult(fmt.Sprintf("exporting report: %v", err)), nil, nil
			}
			return textResult(string(raw)), nil, nil
		},
	)

	addTypedTool(s, "reports_scheduled_runs", "List JumpCloud scheduled-report runs. Provide schedule_id to list only that schedule's runs; omit for all runs.",
		func(ctx context.Context, req *mcp.CallToolRequest, args reportRunsInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			endpoint := "/reports/scheduled/runs"
			if args.ScheduleID != "" {
				endpoint = "/reports/scheduled/" + args.ScheduleID + "/runs"
			}
			result, err := client.ListAll(ctx, endpoint, api.V2ListOptions{Limit: args.Limit, ResponseKey: report.RunsListKey})
			if err != nil {
				return errorResult(fmt.Sprintf("listing scheduled runs: %v", err)), nil, nil
			}
			return rawListPage(result.Data)
		},
	)

	addTypedTool(s, "reports_scheduled_run_get", "Get a single JumpCloud scheduled-report run by id (GET /reports/scheduled/runs/{id}).",
		func(ctx context.Context, req *mcp.CallToolRequest, args getInput) (*mcp.CallToolResult, any, error) {
			client, err := newV2ClientFunc()
			if err != nil {
				return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
			}
			raw, err := client.Get(ctx, "/reports/scheduled/runs/"+args.Identifier)
			if err != nil {
				return errorResult(fmt.Sprintf("getting scheduled run: %v", err)), nil, nil
			}
			return textResult(string(report.Unwrap(raw, report.RunsGetKey))), nil, nil
		},
	)
}

type reportRunsInput struct {
	ScheduleID string `json:"schedule_id,omitempty" jsonschema:"Optional scheduled-report id; when set, lists only that schedule's runs"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
}

type reportWriteInput struct {
	ReportJSON string `json:"report_json" jsonschema:"Raw JSON for the report object (bare, or wrapped in its envelope key as returned by the get tool)"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to apply. Without this the tool returns a plan."`
}

type reportUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or id of the report to update"`
	ReportJSON string `json:"report_json" jsonschema:"Raw JSON for the report object (bare, or wrapped in its envelope key)"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to apply. Without this the tool returns a plan."`
}

type reportExportInput struct {
	ReportName        string `json:"report_name" jsonschema:"Name for the exported report"`
	FromTemplate      string `json:"from_template,omitempty" jsonschema:"Built-in template id/name to export (pulls its searchRequest)"`
	SearchRequestJSON string `json:"search_request_json,omitempty" jsonschema:"Raw JSON searchRequest object (alternative to from_template)"`
	ExportType        string `json:"export_type,omitempty" jsonschema:"Export format (default csv)"`
	NotifyByEmail     bool   `json:"notify_by_email,omitempty" jsonschema:"Also email the download link to the account"`
	Execute           bool   `json:"execute,omitempty" jsonschema:"Set to true to export. Without this the tool returns a plan."`
}

// resolveReportID resolves a report identifier to its id, short-circuiting the
// two id shapes (24-hex ObjectId and scheduled's UUID) before name resolution.
func resolveReportID(ctx context.Context, client *api.V2Client, f report.Family, identifier string) (string, error) {
	if report.LooksLikeID(identifier) {
		return identifier, nil
	}
	r := resolve.NewV2Resolver(client)
	return r.Resolve(ctx, identifier, resolve.ResourceConfig{
		CacheKey:     "reports-" + f.Name,
		ListEndpoint: f.ListEndpoint,
		NameField:    f.NameField,
		IDField:      f.IDField,
		ResponseKey:  f.ListKey,
	})
}

// healthRuleName extracts a rule's name from a raw rule object for plan output.
func healthRuleName(rule json.RawMessage) string {
	var r struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(rule, &r) == nil && r.Name != "" {
		return r.Name
	}
	return "(unnamed rule)"
}

type healthRuleStatusInput struct {
	Identifier string `json:"identifier" jsonschema:"Rule objectId or name"`
	Status     string `json:"status" jsonschema:"New status: enabled or disabled"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to apply the status change. Without this the tool returns a plan."`
}

type healthRuleCreateInput struct {
	RuleJSON string `json:"rule_json" jsonschema:"Raw JSON for the rule object (bare, or wrapped in {\"rule\": …} as returned by health_rules_get)"`
	Execute  bool   `json:"execute,omitempty" jsonschema:"Set to true to create. Without this the tool returns a plan."`
}

type healthRuleUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the rule to update"`
	RuleJSON   string `json:"rule_json" jsonschema:"Raw JSON for the rule object (bare, or wrapped in {\"rule\": …} as returned by health_rules_get)"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to apply the update. Without this the tool returns a plan."`
}

// notificationConfigFromArgs resolves the config block for a channel create:
// config_json (raw JSON) takes precedence; otherwise a webhook is built from
// url. Email/slack without config_json is an error (their nested arrays can't
// be expressed as flat fields).
func notificationConfigFromArgs(args notificationChannelCreateInput, apiType string) (map[string]any, error) {
	if args.ConfigJSON != "" {
		var cfg map[string]any
		if err := json.Unmarshal([]byte(args.ConfigJSON), &cfg); err != nil {
			return nil, fmt.Errorf("parsing config_json: %w", err)
		}
		return cfg, nil
	}
	if apiType == "CHANNEL_TYPE_WEBHOOK" {
		if args.URL == "" {
			return nil, fmt.Errorf("webhook channels require url (or config_json)")
		}
		return notification.BuildWebhookConfig(args.URL, args.AuthType, args.AuthToken, "", "", args.SSLVerification), nil
	}
	return nil, fmt.Errorf("type %s requires config_json with the recipient/channel config (only webhook is expressible with fields)", args.Type)
}

type notificationChannelCreateInput struct {
	Name            string `json:"name" jsonschema:"Channel name"`
	Type            string `json:"type" jsonschema:"Channel type: webhook, email, or slack"`
	Description     string `json:"description,omitempty" jsonschema:"Channel description"`
	Enabled         bool   `json:"enabled,omitempty" jsonschema:"Whether the channel is enabled"`
	URL             string `json:"url,omitempty" jsonschema:"Webhook URL (webhook type)"`
	AuthType        string `json:"auth_type,omitempty" jsonschema:"Webhook auth type"`
	AuthToken       string `json:"auth_token,omitempty" jsonschema:"Webhook bearer/auth token"`
	SSLVerification bool   `json:"ssl_verification,omitempty" jsonschema:"Verify the webhook's TLS certificate"`
	ConfigJSON      string `json:"config_json,omitempty" jsonschema:"Raw JSON for the config object (email/slack, or advanced webhook)"`
	Execute         bool   `json:"execute,omitempty" jsonschema:"Set to true to create. Without this the tool returns a plan."`
}

type notificationChannelUpdateInput struct {
	Identifier  string `json:"identifier" jsonschema:"Name or ID of the channel to update"`
	Name        string `json:"name,omitempty" jsonschema:"New channel name"`
	Description string `json:"description,omitempty" jsonschema:"New channel description"`
	Enabled     *bool  `json:"enabled,omitempty" jsonschema:"Enable or disable the channel (true or false). Omit to leave unchanged."`
	URL         string `json:"url,omitempty" jsonschema:"New webhook URL (webhook channels)"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set to true to apply the update. Without this the tool returns a plan."`
}

// alertsSubList fetches a wrapped sub-resource list ({key:[...]}) of an alert
// and returns the unwrapped array, resolving the identifier first.
func alertsSubList(ctx context.Context, identifier, subPath, key string) (*mcp.CallToolResult, any, error) {
	client, err := newV2ClientFunc()
	if err != nil {
		return errorResult(fmt.Sprintf("creating API client: %v", err)), nil, nil
	}
	r := resolve.NewV2Resolver(client)
	id, err := r.Resolve(ctx, identifier, resolve.AlertConfig)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	raw, err := client.Get(ctx, "/alerts/"+id+subPath)
	if err != nil {
		return errorResult(fmt.Sprintf("listing alert %s: %v", key, err)), nil, nil
	}
	var wrap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return errorResult(fmt.Sprintf("parsing response: %v", err)), nil, nil
	}
	var items []json.RawMessage
	if arr := wrap[key]; arr != nil {
		_ = json.Unmarshal(arr, &items)
	}
	return rawListPage(items)
}

type alertNoteInput struct {
	Identifier string `json:"identifier" jsonschema:"Alert objectId or title"`
	Note       string `json:"note" jsonschema:"The triage note text"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to add the note. Without this the tool returns a plan."`
}

type alertStatusInput struct {
	Identifier string `json:"identifier" jsonschema:"Alert objectId or title"`
	Status     string `json:"status" jsonschema:"New status: open, acknowledged, or resolved"`
	Remark     string `json:"remark,omitempty" jsonschema:"Optional remark recorded with the status change"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to apply the status change. Without this the tool returns a plan."`
}

// alertsBulkInput is the shared filter for the bulk-delete/bulk-update tools.
type alertsBulkInput struct {
	Category       []string `json:"category,omitempty" jsonschema:"Filter by category (system, directory, admin, …) or raw ALERT_CATEGORY_*"`
	Severity       []string `json:"severity,omitempty" jsonschema:"Filter by severity (low, medium, high)"`
	Status         []string `json:"status,omitempty" jsonschema:"Filter by status (open, acknowledged, resolved, …)"`
	SourceType     []string `json:"source_type,omitempty" jsonschema:"Filter by source type (device, user, policy, …)"`
	SourceID       []string `json:"source_id,omitempty" jsonschema:"Filter by source objectId"`
	Title          string   `json:"title,omitempty" jsonschema:"Filter by alert title"`
	OccurredAfter  string   `json:"occurred_after,omitempty" jsonschema:"Filter to alerts last occurring after this RFC3339 time"`
	OccurredBefore string   `json:"occurred_before,omitempty" jsonschema:"Filter to alerts last occurring before this RFC3339 time"`
	ExcludeIDs     []string `json:"exclude_ids,omitempty" jsonschema:"Alert objectIds to exclude from the match"`
	Execute        bool     `json:"execute,omitempty" jsonschema:"Set to true to apply. Without this the tool returns a plan."`
}

func (a alertsBulkInput) filterInput() alert.BulkFilterInput {
	return alert.BulkFilterInput{
		Category:       a.Category,
		Severity:       a.Severity,
		Status:         a.Status,
		SourceType:     a.SourceType,
		SourceID:       a.SourceID,
		Title:          a.Title,
		OccurredAfter:  a.OccurredAfter,
		OccurredBefore: a.OccurredBefore,
	}
}

func (a alertsBulkInput) planDetails() map[string]string {
	d := map[string]string{}
	add := func(k string, vs []string) {
		if len(vs) > 0 {
			d[k] = strings.Join(vs, ", ")
		}
	}
	add("category", a.Category)
	add("severity", a.Severity)
	add("status", a.Status)
	add("source_type", a.SourceType)
	add("source_id", a.SourceID)
	if a.Title != "" {
		d["title"] = a.Title
	}
	if a.OccurredAfter != "" {
		d["occurred_after"] = a.OccurredAfter
	}
	if a.OccurredBefore != "" {
		d["occurred_before"] = a.OccurredBefore
	}
	if len(a.ExcludeIDs) > 0 {
		d["exclude_ids"] = strings.Join(a.ExcludeIDs, ", ")
	}
	return d
}

// alertsBulkUpdateInput adds the target status/remark to the shared bulk filter.
type alertsBulkUpdateInput struct {
	alertsBulkInput
	SetStatus string `json:"set_status" jsonschema:"New status to apply: open, acknowledged, or resolved"`
	Remark    string `json:"remark,omitempty" jsonschema:"Optional remark recorded with the change"`
}

type serviceAccountCreateInput struct {
	Name     string `json:"name" jsonschema:"Service account name"`
	Role     string `json:"role" jsonschema:"Role name or ID to scope the account"`
	AuthType string `json:"auth_type" jsonschema:"Credential type: api_key or client_secret"`
	Lifetime string `json:"lifetime,omitempty" jsonschema:"Credential lifetime: 30 Days, 60 Days, 90 Days, or 365 Days (default 90 Days)"`
	Execute  bool   `json:"execute,omitempty" jsonschema:"Set to true to create. Without this the tool returns a plan."`
}

type serviceAccountRotateInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the service account"`
	AuthType   string `json:"auth_type" jsonschema:"Credential type: api_key or client_secret"`
	Lifetime   string `json:"lifetime,omitempty" jsonschema:"Credential lifetime: 30 Days, 60 Days, 90 Days, or 365 Days (default 90 Days)"`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to rotate. Without this the tool returns a plan."`
}

type serviceAccountRevokeInput struct {
	Identifier   string `json:"identifier" jsonschema:"Name or ID of the service account"`
	AuthConfigID string `json:"auth_config_id" jsonschema:"The auth-config id to revoke (from the account's authConfigList)"`
	Execute      bool   `json:"execute,omitempty" jsonschema:"Set to true to revoke. Without this the tool returns a plan."`
}

type roleCreateInput struct {
	Name        string `json:"name" jsonschema:"Role name"`
	Scopes      string `json:"scopes" jsonschema:"Comma-separated API scopes (e.g. users,groups,commands)"`
	Description string `json:"description,omitempty" jsonschema:"Role description"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set to true to create. Without this the tool returns a plan."`
}

type roleUpdateInput struct {
	Identifier  string `json:"identifier" jsonschema:"Name or ID of the role to update"`
	Name        string `json:"name,omitempty" jsonschema:"New role name"`
	Scopes      string `json:"scopes,omitempty" jsonschema:"New comma-separated API scopes (replaces the set)"`
	Description string `json:"description,omitempty" jsonschema:"New role description"`
	Execute     bool   `json:"execute,omitempty" jsonschema:"Set to true to apply the update. Without this the tool returns a plan."`
}

// savedViewListInput adds a source convenience filter to the standard list args.
type savedViewListInput struct {
	Limit  int      `json:"limit,omitempty" jsonschema:"Maximum number of results to return (0 = all)"`
	Sort   string   `json:"sort,omitempty" jsonschema:"Field to sort by. Prefix with - for descending"`
	Filter []string `json:"filter,omitempty" jsonschema:"Filter expressions (e.g. shared=true)"`
	Source string   `json:"source,omitempty" jsonschema:"Show only views for this list (e.g. devices, users, user_groups, systems, policies)"`
}

type savedViewCreateInput struct {
	Name      string `json:"name" jsonschema:"Saved view name"`
	Source    string `json:"source" jsonschema:"List the view belongs to (e.g. devices, users, user_groups, systems, policies)"`
	Columns   string `json:"columns,omitempty" jsonschema:"Comma-separated column set"`
	Sort      string `json:"sort,omitempty" jsonschema:"Sort field for the view"`
	Shared    bool   `json:"shared,omitempty" jsonschema:"Make the view visible to all admins"`
	IsDefault bool   `json:"is_default,omitempty" jsonschema:"Make this the default view for its source"`
	Execute   bool   `json:"execute,omitempty" jsonschema:"Set to true to create. Without this the tool returns a plan."`
}

type savedViewUpdateInput struct {
	Identifier string `json:"identifier" jsonschema:"Name or ID of the saved view to update"`
	Name       string `json:"name,omitempty" jsonschema:"New saved view name"`
	Columns    string `json:"columns,omitempty" jsonschema:"New comma-separated column set (replaces the set)"`
	Sort       string `json:"sort,omitempty" jsonschema:"New sort field"`
	Shared     *bool  `json:"shared,omitempty" jsonschema:"Set the shared flag (true or false). Omit to leave unchanged."`
	Execute    bool   `json:"execute,omitempty" jsonschema:"Set to true to apply the update. Without this the tool returns a plan."`
}

// fetchSavedViewMCP reads a saved-view object out of the list by id —
// /saved-views has no GET-by-id endpoint (verified live 2026-07-31).
func fetchSavedViewMCP(ctx context.Context, client *api.V2Client, id string) (map[string]any, error) {
	result, err := client.ListAll(ctx, "/saved-views", api.V2ListOptions{ResponseKey: "views"})
	if err != nil {
		return nil, err
	}
	unreadable := 0
	for _, raw := range result.Data {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			unreadable++
			continue
		}
		if s, _ := obj["id"].(string); s == id {
			return obj, nil
		}
	}
	if unreadable > 0 {
		return nil, fmt.Errorf("saved view %q not found among the readable records; %d of %d saved views could not be read, so it may be one of them", id, unreadable, len(result.Data))
	}
	return nil, fmt.Errorf("saved view %q not found", id)
}

// splitCSV turns a comma-separated value into a trimmed, empty-free slice.
func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// jsonResult creates a JSON result from a value.
func jsonResult(v any) (*mcp.CallToolResult, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshaling result: %w", err)
	}
	if tooBig := guardResultSize(string(data)); tooBig != nil {
		return tooBig, nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(data)},
		},
	}, nil
}

// errorResult creates an error result.
func errorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: msg},
		},
		IsError: true,
	}
}
