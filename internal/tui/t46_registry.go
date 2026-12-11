package tui

import (
	"strconv"
	"strings"
)

// descriptions is the one-line text Home shows for the focused entry. Keyed by
// registry key (children included); Describe falls back to a generated line.
var descriptions = map[string]string{
	"ad":                          "Active Directory domains and their agents.",
	"cloud-directories":           "Google Workspace and Microsoft 365 directory connections.",
	"directories":                 "Inventory of every directory integration, with OAuth health.",
	"user-groups":                 "Groups of users and their members.",
	"users":                       "User accounts: search, lock, reset MFA and more.",
	"workday":                     "Workday HR integrations.",
	"apple-mdm":                   "Apple MDM servers and enrolled Apple devices.",
	"apple-mdm-custom-policies":   "Existing custom Apple MDM configuration profile policies.",
	"apple-mdm-payloads":          "Browse Apple payload schemas and author a configuration profile.",
	"assets":                      "Device, accessory and location asset inventory.",
	"commands":                    "Saved commands, their targets and results.",
	"device-groups":               "Groups of devices and their members.",
	"device-settings":             "Org-wide device sign-in and password sync settings.",
	"devices":                     "Managed devices: search, lock, restart and more.",
	"google-emm":                  "Google Enterprise Mobility Management (Android) enterprises.",
	"patch-management":            "OS update policies grouped by platform.",
	"policies":                    "Device policies and their results.",
	"policy-groups":               "Groups of policies applied together.",
	"policy-templates":            "Catalog of policy templates.",
	"software":                    "Software applications deployed to devices.",
	"system-insights":             "Query osquery system tables across devices.",
	"windows-mdm-custom-policies": "Existing custom Windows MDM (OMA-URI and registry) policies.",
	"windows-mdm-csp":             "Browse Windows CSP settings and author an OMA-URI policy.",
	"windows-mdm-registry":        "Author a Windows registry policy.",
	"agent-groups":                "Groups of AI agents.",
	"agents":                      "AI agents registered in the org.",
	"app-templates":               "Catalog of application templates.",
	"apps":                        "SSO applications and who can use them.",
	"identity-providers":          "External identity providers.",
	"ldap":                        "LDAP servers and Samba domains.",
	"password-manager":            "Password Manager users and groups.",
	"password-vault":              "Password Vault credentials, websites, folders and users.",
	"radius":                      "RADIUS servers.",
	"roles":                       "Admin roles and their permissions.",
	"saas-management":             "SaaS applications, accounts and licenses.",
	"service-accounts":            "Service accounts and their credentials.",
	"access-cert":                 "Access certification campaigns and runs.",
	"auth-policies":               "Conditional access policies.",
	"iplists":                     "IP address lists used by policies.",
	"identity-risk":               "Risk detections and risky identities.",
	"mfa-overview":                "MFA posture: org settings and per-factor enrollment.",
	"password-policies":           "Org password policy settings.",
	"bundles":                     "Versioned security baselines: preview, apply and check drift.",
	"alerts":                      "Alerts raised by health rules.",
	"insights":                    "Query the Directory Insights audit log.",
	"health-rule-templates":       "Catalog of health rule templates.",
	"health-rules":                "Rules that raise health alerts.",
	"notification-channels":       "Where alerts are delivered.",
	"reports":                     "Report templates, saved, custom and scheduled reports.",
	"recipes":                     "Multi-step workflows: preview, then run.",
	"workflow-runs":               "Runs of automation workflows.",
	"workflow-templates":          "Templates to start a new workflow from.",
	"workflows":                   "Automation workflows.",
	"admins":                      "Administrators of this org.",
	"custom-emails":               "Custom email templates.",
	"duo":                         "Duo Security applications.",
	"org":                         "Organization details and settings.",
	"saved-views":                 "Saved views of lists and reports.",
	"user-states":                 "Scheduled user state changes.",
}

// singulars are the human singular nouns for entries whose list name does not
// singularise by trimming a plural "s".
var singulars = map[string]string{
	"users": "user", "devices": "device", "policies": "policy", "directories": "directory",
	"apps": "application", "admins": "administrator", "iplists": "IP list", "auth-policies": "auth policy",
	"ad": "Active Directory", "ldap": "LDAP server", "radius": "RADIUS server", "org": "organization",
	"insights": "Directory Insights", "system-insights": "System Insights table", "software": "software app",
	"assets": "asset", "reports": "report", "recipes": "recipe", "bundles": "bundle",
	"health-rules": "health rule", "password-policies": "password policy", "patch-management": "patch policy",
	"duo": "Duo application", "saas-management": "SaaS application", "user-groups": "user group", "device-groups": "device group",
}

// SingularName is the human singular noun for one item of this entry
// ("user", "device group"), for titles such as "New user".
func (e ResourceEntry) SingularName() string {
	if s, ok := singulars[e.Key]; ok {
		return s
	}
	n := strings.ToLower(e.DisplayName)
	switch {
	case strings.HasSuffix(n, "ies"):
		return n[:len(n)-3] + "y"
	case strings.HasSuffix(n, "ses"), strings.HasSuffix(n, "ss"):
		return strings.TrimSuffix(n, "es")
	case strings.HasSuffix(n, "s"):
		return n[:len(n)-1]
	}
	return n
}

// Describe is the one-line description of the entry.
func (e ResourceEntry) Describe() string {
	if e.Description != "" {
		return e.Description
	}
	if d, ok := descriptions[e.Key]; ok {
		return d
	}
	if len(e.SubMenu) > 0 {
		return "Choose from " + strconv.Itoa(len(e.SubMenu)) + " areas."
	}
	return "Browse " + strings.ToLower(e.DisplayName) + "."
}

// bespokeReadOnly are the entries with a screen of their own (no list
// endpoint, no schema verbs) that only read. Every other bespoke screen writes
// through its own plan and confirm flow.
var bespokeReadOnly = map[string]bool{"mfa-overview": true, "directories": true, "patch-management": true}

// WriteCapable reports whether any screen behind this entry can offer a write,
// before the session's role is considered: a create/update/delete verb, an
// association edit, or an authoring screen. Sub-menus report false because
// their children decide.
func (e ResourceEntry) WriteCapable() bool {
	switch {
	case e.Authoring:
		return true
	case e.ListFunc != nil || len(e.SubMenu) > 0:
		return false
	}
	for _, v := range e.Schema.Verbs {
		if v == "create" || v == "update" || v == "delete" {
			return true
		}
	}
	if e.GraphSourceType != "" && len(ValidAssocTargets[e.GraphSourceType]) > 0 {
		return true
	}
	if e.ListEndpoint == "" && len(e.Schema.Verbs) == 0 && e.Key != "" {
		return !bespokeReadOnly[e.Key]
	}
	return false
}

// FlattenEntries lists entries and, depth first, every sub-menu child.
func FlattenEntries(entries []ResourceEntry) []ResourceEntry {
	var out []ResourceEntry
	for _, e := range entries {
		out = append(out, e)
		out = append(out, FlattenEntries(e.SubMenu)...)
	}
	return out
}

// FindEntry looks up an entry by registry key among entries and their
// sub-menu children. It is the one lookup behind Home, pins and the palette.
func FindEntry(entries []ResourceEntry, key string) (ResourceEntry, bool) {
	for _, e := range FlattenEntries(entries) {
		if e.Key == key {
			return e, true
		}
	}
	return ResourceEntry{}, false
}
