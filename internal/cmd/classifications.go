package cmd

// commandClass is the central source of truth for every leaf command's
// mutation class. Each leaf in the Cobra tree MUST have an entry here;
// TestEveryLeafIsClassified fails CI when an unclassified leaf is added.
//
// Use the constants from annotations.go (ClassReadOnly / ClassMutating /
// ClassDestructive / ClassInternal). See those docs for the semantic
// boundaries between the four classes.
//
// Ordering: alphabetical by command path. Keep it that way — the lint
// test prints unclassified paths in sorted order, so insertion is
// trivially location-able.
var commandClass = map[string]string{
	// access-requests — admin-approval workflow for sensitive grants.
	"jc access-requests create": ClassMutating,
	"jc access-requests get":    ClassReadOnly,
	"jc access-requests list":   ClassReadOnly, // hidden; explains that the API has no list
	"jc access-requests find":   ClassReadOnly,
	"jc access-requests revoke": ClassDestructive,
	"jc access-requests update": ClassMutating,

	// ad — Active Directory integration.
	"jc ad create": ClassMutating,
	"jc ad delete": ClassDestructive,
	"jc ad get":    ClassReadOnly,
	"jc ad list":   ClassReadOnly,
	"jc ad update": ClassMutating,

	// ad translation-rules — AD attribute mapping (KLA-485). bulk is
	// destructive: one body can carry deleteTranslationRuleObjectIds.
	"jc ad translation-rules list":            ClassReadOnly,
	"jc ad translation-rules recommendations": ClassReadOnly,
	"jc ad translation-rules preview":         ClassReadOnly,
	"jc ad translation-rules create":          ClassMutating,
	"jc ad translation-rules update":          ClassMutating,
	"jc ad translation-rules delete":          ClassDestructive,
	"jc ad translation-rules bulk":            ClassDestructive,

	// api — one raw request. Classed by worst-case capability: a raw DELETE
	// can remove anything the key can reach, so every write verb is
	// destructive regardless of the path it is pointed at.
	"jc api delete": ClassDestructive,
	"jc api get":    ClassReadOnly,
	"jc api patch":  ClassDestructive,
	"jc api post":   ClassDestructive,
	"jc api put":    ClassDestructive,

	// agents / agent-groups — AI Agent Identities. Reads only in this PR;
	// lifecycle and membership writes follow, and the three credential
	// writes ship CLI-only.
	//
	// "agents credentials list" is read-only on the strength of a property
	// of the endpoint, not of the name: it returns a client id, type, status
	// and expiry, and never a secret — verified against every agent on a
	// live tenant. Creating a credential is the call that returns one, and
	// it is not in this PR.
	"jc ai-gateway servers list":       ClassReadOnly,
	"jc ai-gateway servers get":        ClassReadOnly,
	"jc ai-gateway redirect-uris list": ClassReadOnly,
	"jc ai-gateway catalog resolve":    ClassReadOnly,
	"jc ai-gateway catalog connector":  ClassReadOnly,
	"jc agents list":                   ClassReadOnly,
	"jc agents get":                    ClassReadOnly,
	"jc agents memberof":               ClassReadOnly,
	"jc agents applications":           ClassReadOnly,
	"jc agents credentials list":       ClassReadOnly,
	// The three credential writes. CLI-only: no MCP tool exists for any of
	// them, and internal/mcp/no_secret_tools_test.go enforces that.
	//
	// create is DESTRUCTIVE rather than mutating, which looks wrong for a
	// verb that creates something and is not. It is the only call in this
	// API that returns a client secret, and the secret is returned once —
	// so the irrecoverable thing is not the record but the disclosure. The
	// worst-case rule is about what cannot be undone, and a disclosed
	// secret cannot.
	//
	// delete is destructive for the ordinary reason, with an extra edge: an
	// agent holds only one credential, so deleting it locks the agent out
	// until a new one is created.
	"jc agents credentials create": ClassDestructive,
	"jc agents credentials update": ClassMutating,
	"jc agents credentials delete": ClassDestructive,
	"jc agent-groups list":         ClassReadOnly,
	"jc agent-groups get":          ClassReadOnly,
	"jc agent-groups members":      ClassReadOnly,
	"jc agent-groups associations": ClassReadOnly,

	// The lifecycle and membership writes. Ten API operations become twelve
	// commands, because the two membership endpoints each serve both
	// directions through an "op" field — there is no DELETE on either.
	//
	// suspend is destructive and activate is mutating, on the precedent of
	// `jc users lock` and `jc users unlock`: suspending an agent stops its
	// credentials working immediately, so the harm is to the work in flight
	// even though the record is untouched and the change is reversible.
	//
	// The two remove verbs are destructive for the same reason `jc groups
	// remove-member` is: revoking access interrupts whatever was using it.
	"jc agents register": ClassMutating,
	"jc agents update":   ClassMutating,
	"jc agents suspend":  ClassDestructive,
	"jc agents activate": ClassMutating,
	"jc agents delete":   ClassDestructive,

	"jc agent-groups create":        ClassMutating,
	"jc agent-groups update":        ClassMutating,
	"jc agent-groups delete":        ClassDestructive,
	"jc agent-groups add-member":    ClassMutating,
	"jc agent-groups remove-member": ClassDestructive,
	"jc agent-groups assign-app":    ClassMutating,
	"jc agent-groups unassign-app":  ClassDestructive,

	// identity-risk — risk detections. Reads, plus one write that cannot be
	// undone: the API refuses every change to a detection once it is
	// resolved, including reopening it, so resolve is classed destructive
	// on the worst-case rule rather than mutating.
	"jc identity-risk events list":      ClassReadOnly,
	"jc identity-risk events get":       ClassReadOnly,
	"jc identity-risk events resolve":   ClassDestructive,
	"jc identity-risk identities list":  ClassReadOnly,
	"jc identity-risk identities get":   ClassReadOnly,
	"jc identity-risk identities trend": ClassReadOnly,
	"jc identity-risk stats":            ClassReadOnly,
	"jc identity-risk login-types":      ClassReadOnly,
	"jc identity-risk geolocations":     ClassReadOnly,
	// A POST that reads: the body carries the filter, nothing changes.
	"jc identity-risk timeline":      ClassReadOnly,
	"jc identity-risk settings list": ClassReadOnly,
	"jc identity-risk settings set":  ClassMutating,

	// password-vault — the replacement for Password Manager. Tenant scope
	// only in this PR: credentials, folders and websites follow.
	"jc password-vault status":                        ClassReadOnly,
	"jc password-vault settings get":                  ClassReadOnly,
	"jc password-vault settings default-permissions":  ClassReadOnly,
	"jc password-vault overview":                      ClassReadOnly,
	"jc password-vault users list":                    ClassReadOnly,
	"jc password-vault users self":                    ClassReadOnly,
	"jc password-vault users jc-managed":              ClassReadOnly,
	"jc password-vault users active-pwm-tenants":      ClassReadOnly,
	"jc password-vault groups list":                   ClassReadOnly,
	"jc password-vault groups all":                    ClassReadOnly,
	"jc password-vault groups members":                ClassReadOnly,
	"jc password-vault groups resources":              ClassReadOnly,
	"jc password-vault groups assignable-resources":   ClassReadOnly,
	"jc password-vault credentials activities":        ClassReadOnly,
	"jc password-vault credentials columns":           ClassReadOnly,
	"jc password-vault credentials get":               ClassReadOnly,
	"jc password-vault credentials history":           ClassReadOnly,
	"jc password-vault credentials list":              ClassReadOnly,
	"jc password-vault credentials managers":          ClassReadOnly,
	"jc password-vault folders edit-view":             ClassReadOnly,
	"jc password-vault folders get":                   ClassReadOnly,
	"jc password-vault folders items":                 ClassReadOnly,
	"jc password-vault folders list":                  ClassReadOnly,
	"jc password-vault folders managers":              ClassReadOnly,
	"jc password-vault websites activities":           ClassReadOnly,
	"jc password-vault websites columns":              ClassReadOnly,
	"jc password-vault websites connect-links":        ClassReadOnly,
	"jc password-vault websites get":                  ClassReadOnly,
	"jc password-vault websites list":                 ClassReadOnly,
	"jc password-vault websites managers":             ClassReadOnly,
	"jc password-vault websites parameters-extension": ClassReadOnly,
	"jc password-vault credentials create":            ClassMutating,
	"jc password-vault credentials delete":            ClassDestructive,
	"jc password-vault credentials archive":           ClassMutating,
	"jc password-vault credentials unarchive":         ClassMutating,
	"jc password-vault credentials clone":             ClassDestructive,
	"jc password-vault folders create":                ClassMutating,
	"jc password-vault folders rename":                ClassMutating,
	"jc password-vault folders delete":                ClassDestructive,
	"jc password-vault folders add-items":             ClassMutating,
	"jc password-vault websites create":               ClassMutating,
	"jc password-vault websites delete":               ClassDestructive,
	"jc password-vault websites clone":                ClassDestructive,
	// The secret readers. read-only by the letter of the rule — they mutate
	// nothing — and that is exactly why they are CLI-only: the MCP safety
	// model classifies by mutation, so these would pass every gate it has
	// while the harm happens the moment a value reaches a transcript.
	"jc password-vault credentials secret":      ClassReadOnly,
	"jc password-vault credentials secret-v2":   ClassReadOnly,
	"jc password-vault credentials with-secret": ClassReadOnly,
	"jc password-vault credentials mfa-code":    ClassReadOnly,
	"jc password-vault tags list":               ClassReadOnly,

	// upgrade — replaces jc's own binary. Never touches the JumpCloud API,
	// so it is internal by the letter of the rule; but it rewrites the
	// executable, which is as consequential as anything here, and the
	// command confirms and supports --plan accordingly.
	"jc upgrade": ClassInternal,

	// admins — JumpCloud admin user mgmt.
	"jc admins create": ClassMutating,
	"jc admins delete": ClassDestructive,
	"jc admins get":    ClassReadOnly,
	"jc admins list":   ClassReadOnly,
	"jc admins update": ClassMutating,

	// alerts — Monitoring & Alerting triage (V2).
	"jc alerts list":        ClassReadOnly,
	"jc alerts get":         ClassReadOnly,
	"jc alerts stats":       ClassReadOnly,
	"jc alerts occurrences": ClassReadOnly,
	"jc alerts notes":       ClassReadOnly,
	"jc alerts add-note":    ClassMutating,
	"jc alerts status":      ClassMutating,
	"jc alerts delete":      ClassDestructive,
	"jc alerts bulk-delete": ClassDestructive,
	"jc alerts bulk-update": ClassMutating,

	// search — v1 resource-index search (read-only, POST is a query).
	"jc search systems":         ClassReadOnly,
	"jc search users":           ClassReadOnly,
	"jc search commands":        ClassReadOnly,
	"jc search command-results": ClassReadOnly,

	// reports — read-only report browsing (v1 covers reads; writes are a follow-up).
	"jc reports templates list": ClassReadOnly,
	"jc reports templates get":  ClassReadOnly,
	"jc reports saved list":     ClassReadOnly,
	"jc reports saved get":      ClassReadOnly,
	"jc reports custom list":    ClassReadOnly,
	"jc reports custom get":     ClassReadOnly,
	"jc reports builder list":   ClassReadOnly,
	"jc reports builder get":    ClassReadOnly,
	"jc reports scheduled list": ClassReadOnly,
	"jc reports scheduled get":  ClassReadOnly,
	"jc reports scheduled runs": ClassReadOnly,
	"jc reports scheduled run":  ClassReadOnly,

	// reports writes — create/update/delete across writable families + export.
	"jc reports custom create":     ClassMutating,
	"jc reports custom update":     ClassMutating,
	"jc reports custom delete":     ClassDestructive,
	"jc reports builder create":    ClassMutating,
	"jc reports builder update":    ClassMutating,
	"jc reports builder delete":    ClassDestructive,
	"jc reports scheduled create":  ClassMutating,
	"jc reports scheduled update":  ClassMutating,
	"jc reports scheduled delete":  ClassDestructive,
	"jc reports scheduled trigger": ClassMutating,
	"jc reports export":            ClassMutating,

	// alerts rules — health-monitoring rule management (V2).
	"jc alerts rules list":           ClassReadOnly,
	"jc alerts rules get":            ClassReadOnly,
	"jc alerts rules stats":          ClassReadOnly,
	"jc alerts rules templates list": ClassReadOnly,
	"jc alerts rules templates get":  ClassReadOnly,
	"jc alerts rules status":         ClassMutating,
	"jc alerts rules create":         ClassMutating,
	"jc alerts rules update":         ClassMutating,
	"jc alerts rules delete":         ClassDestructive,

	// app-templates — read-only catalog.
	"jc app-templates get":  ClassReadOnly,
	"jc app-templates list": ClassReadOnly,

	// apple-mdm — MDM tenant + payloads catalog (KLA-449..452 arc).
	"jc apple-mdm create":              ClassMutating,
	"jc apple-mdm delete":              ClassDestructive,
	"jc apple-mdm devices":             ClassReadOnly,
	"jc apple-mdm enrollment-profiles": ClassReadOnly,
	"jc apple-mdm get":                 ClassReadOnly,
	"jc apple-mdm list":                ClassReadOnly,

	// ADE / ABM / ADUE reads (KLA-485). All read-only: every one of these is
	// a GET, and none returns a secret. The two secret-bearing reads in this
	// area -- recovery lock password and device lock PIN -- are deliberately
	// not here, and ship separately.
	"jc apple-mdm abm-devices":          ClassReadOnly,
	"jc apple-mdm ade-settings get":     ClassReadOnly,
	"jc apple-mdm ade-settings list":    ClassReadOnly,
	"jc apple-mdm ade-tokens get":       ClassReadOnly,
	"jc apple-mdm ade-tokens list":      ClassReadOnly,
	"jc apple-mdm ade-tokens org-names": ClassReadOnly,
	"jc apple-mdm ade-tokens stats":     ClassReadOnly,
	"jc apple-mdm adue config":          ClassReadOnly,
	"jc apple-mdm adue get":             ClassReadOnly,
	"jc apple-mdm adue validate":        ClassReadOnly,
	"jc apple-mdm background-tasks":     ClassReadOnly,

	// Slice 4: the ADE/ADUE writes. Mutating, not destructive: each is
	// reversible by the same command, and none reaches a device directly.
	// ade-settings update changes what the NEXT enrollment looks like; adue
	// disable stops new sign-in enrollments until re-enabled.
	"jc apple-mdm ade-settings update":            ClassMutating,
	"jc apple-mdm ade-tokens refresh-abm-devices": ClassMutating,
	"jc apple-mdm adue enable":                    ClassMutating,
	"jc apple-mdm adue disable":                   ClassMutating,

	// The device reads (slice 2). All GETs, so read-only by the letter of the
	// rule — but two of them return the credentials that unlock a Mac, and
	// read-only is exactly why they need saying out loud: a secret read
	// mutates nothing, so it passes every gate built around undoing a change.
	// Both are CLI-only, both print nothing without --reveal, and
	// internal/mcp/no_secret_tools_test.go enforces that no MCP tool reaches
	// them.
	"jc apple-mdm device":                 ClassReadOnly,
	"jc apple-mdm csr":                    ClassReadOnly,
	"jc apple-mdm recovery-lock config":   ClassReadOnly,
	"jc apple-mdm recovery-lock password": ClassReadOnly,
	"jc apple-mdm device-lock state":      ClassReadOnly,
	"jc apple-mdm device-lock pin":        ClassReadOnly,
	// The device actions (slice 3). Classed by worst-case capability, which
	// for most of this family is "a machine someone is using stops being
	// usable". `devices restart` is already destructive here for interrupting
	// user work, and these are the same commands on the Apple MDM route.
	//
	// The three that only ask a question are mutating rather than read-only
	// because they POST and queue a command on the device; none of them
	// changes anything a user would notice.
	"jc apple-mdm erase":                       ClassDestructive,
	"jc apple-mdm unenroll":                    ClassDestructive,
	"jc apple-mdm shutdown":                    ClassDestructive,
	"jc apple-mdm restart":                     ClassDestructive, // interrupts user work
	"jc apple-mdm clear-passcode":              ClassDestructive, // removes a security control
	"jc apple-mdm clear-restrictions-password": ClassDestructive,
	"jc apple-mdm clear-activation-lock":       ClassDestructive,
	"jc apple-mdm lost-mode enable":            ClassDestructive, // locks the device
	"jc apple-mdm lost-mode disable":           ClassDestructive, // unlocks a device reported lost
	"jc apple-mdm os-update schedule":          ClassDestructive, // INSTALL_FORCE_RESTART restarts without asking
	// device-lock send and with-generated-pin lock the machine; the second
	// also returns the PIN, which is why it has no MCP tool at all.
	"jc apple-mdm device-lock send":               ClassDestructive,
	"jc apple-mdm device-lock with-generated-pin": ClassDestructive,
	"jc apple-mdm refresh-activation-lock":        ClassMutating,
	"jc apple-mdm os-update status":               ClassMutating,
	"jc apple-mdm refresh-dep-devices":            ClassMutating,
	// payloads compose: --create-policy turns this into a JC POST
	// (same wire shape as create-policy), so worst-case capability is
	// mutating, not internal. Cursor Bugbot PR #62 catch.
	"jc apple-mdm payloads compose":       ClassMutating,
	"jc apple-mdm payloads create-policy": ClassMutating, // POSTs a JC policy
	"jc apple-mdm payloads list":          ClassReadOnly, // vendored catalog
	"jc apple-mdm payloads show":          ClassReadOnly,
	// payloads template is offline-only — emits a .mobileconfig file
	// and never touches the JC API.
	"jc apple-mdm payloads template": ClassInternal,
	"jc apple-mdm update":            ClassMutating,

	// apps — JC software app records.
	"jc apps create": ClassMutating,
	"jc apps delete": ClassDestructive,
	"jc apps get":    ClassReadOnly,
	"jc apps list":   ClassReadOnly,
	"jc apps update": ClassMutating,

	// ask — LLM-only flow (doesn't touch the JC API directly).
	"jc ask": ClassInternal,

	// assets — asset/accessories/locations tracking.
	"jc assets accessories create": ClassMutating,
	"jc assets accessories delete": ClassDestructive,
	"jc assets accessories get":    ClassReadOnly,
	"jc assets accessories list":   ClassReadOnly,
	"jc assets accessories update": ClassMutating,
	"jc assets devices create":     ClassMutating,
	"jc assets devices delete":     ClassDestructive,
	"jc assets devices get":        ClassReadOnly,
	"jc assets devices list":       ClassReadOnly,
	"jc assets devices update":     ClassMutating,
	"jc assets locations create":   ClassMutating,
	"jc assets locations delete":   ClassDestructive,
	"jc assets locations get":      ClassReadOnly,
	"jc assets locations list":     ClassReadOnly,
	"jc assets locations update":   ClassMutating,

	// audit — local signed-audit verification.
	"jc audit verify": ClassInternal,

	// auth — local credential mgmt; doesn't write to JC.
	"jc auth login":  ClassInternal,
	"jc auth logout": ClassInternal,
	"jc auth status": ClassInternal,
	"jc auth switch": ClassInternal,

	// auth-policies — auth policy lifecycle + simulation.
	"jc auth-policies blast-radius": ClassReadOnly,
	"jc auth-policies create":       ClassMutating,
	"jc auth-policies delete":       ClassDestructive,
	"jc auth-policies disable":      ClassMutating,
	"jc auth-policies enable":       ClassMutating,
	"jc auth-policies get":          ClassReadOnly,
	"jc auth-policies list":         ClassReadOnly,
	"jc auth-policies simulate":     ClassReadOnly,
	"jc auth-policies update":       ClassMutating,

	// bulk — CSV-driven batch ops; every one CAN include delete rows,
	// so worst-case capability is destructive across the board.
	"jc bulk admins":        ClassDestructive,
	"jc bulk device-groups": ClassDestructive,
	"jc bulk devices":       ClassDestructive,
	"jc bulk user-groups":   ClassDestructive,
	"jc bulk users":         ClassDestructive,

	// bundle — security baseline bundles. Authoring/browsing is local;
	// apply creates N policies + a policy group + a binding.
	"jc bundle apply":       ClassMutating, // POSTs policies, policy group, associations
	"jc bundle export":      ClassInternal, // writes a yaml file
	"jc bundle import mscp": ClassInternal, // fetches NIST mSCP (read-only), writes a local yaml
	"jc bundle list":        ClassInternal, // catalog of bundles
	"jc bundle show":        ClassInternal,
	"jc bundle status":      ClassReadOnly, // GETs policy group + members + policies; diffs locally
	"jc bundle validate":    ClassInternal, // offline: embedded Apple catalog + static Windows rules

	// commands — saved-command lifecycle; `run`/`trigger` are remote code execution.
	"jc commands create":  ClassMutating,
	"jc commands delete":  ClassDestructive,
	"jc commands get":     ClassReadOnly,
	"jc commands list":    ClassReadOnly,
	"jc commands results": ClassReadOnly,
	"jc commands run":     ClassDestructive, // runs arbitrary code on devices
	"jc commands trigger": ClassDestructive, // ditto
	"jc commands update":  ClassMutating,

	// config — local config view/edit only.
	"jc config set":  ClassInternal,
	"jc config view": ClassInternal,

	// custom-emails — branding templates.
	"jc custom-emails create":    ClassMutating,
	"jc custom-emails delete":    ClassDestructive,
	"jc custom-emails get":       ClassReadOnly,
	"jc custom-emails templates": ClassReadOnly,
	"jc custom-emails update":    ClassMutating,

	// devices — managed-device lifecycle. lock/erase/restart all impact end-users.
	"jc devices delete":  ClassDestructive,
	"jc devices erase":   ClassDestructive,
	"jc devices fde-key": ClassReadOnly, // reads stored FDE recovery key
	"jc devices get":     ClassReadOnly,
	"jc devices list":    ClassReadOnly,
	"jc devices lock":    ClassDestructive,
	"jc devices restart": ClassDestructive, // interrupts user work
	"jc devices search":  ClassReadOnly,
	"jc devices update":  ClassMutating,

	// devices settings — org-wide device defaults (KLA-485). The set
	// commands change sign-in behaviour for every device in the org, so
	// they are mutating and prompt for confirmation.
	"jc devices settings get":               ClassReadOnly,
	"jc devices settings sign-in get":       ClassReadOnly,
	"jc devices settings sign-in set":       ClassMutating,
	"jc devices settings password-sync get": ClassReadOnly,
	"jc devices settings password-sync set": ClassMutating,

	// workflows — JumpCloud server-side event automation (KLA-485).
	// trigger is destructive rather than merely mutating: its blast radius is
	// whatever the DSL says, and the shipped templates run commands on
	// devices, erase them, and email people. jc cannot bound that, so it gets
	// the strongest friction. validate and explain are local-only.
	"jc workflows list":           ClassReadOnly,
	"jc workflows get":            ClassReadOnly,
	"jc workflows runs list":      ClassReadOnly,
	"jc workflows runs get":       ClassReadOnly,
	"jc workflows templates list": ClassReadOnly,
	"jc workflows templates show": ClassReadOnly,
	"jc workflows templates init": ClassReadOnly,
	"jc workflows event-types":    ClassReadOnly,
	"jc workflows simulate":       ClassReadOnly,
	// Password Manager is read-only by design: the API can create a shared
	// folder and offers no route to delete one, so a write here cannot be
	// undone. Every leaf is a read.
	// Google EMM is read-only by construction: the writes are held back.
	"jc google-emm devices get":                   ClassReadOnly,
	"jc google-emm devices list":                  ClassReadOnly,
	"jc google-emm devices policy-results":        ClassReadOnly,
	"jc google-emm enrollment-tokens get":         ClassReadOnly,
	"jc google-emm enrollment-tokens list":        ClassReadOnly,
	"jc google-emm enterprises connection-status": ClassReadOnly,
	"jc google-emm enterprises get":               ClassReadOnly,
	"jc google-emm enterprises list":              ClassReadOnly,
	"jc password-manager backup-keys":             ClassReadOnly,
	"jc password-manager folders get":             ClassReadOnly,
	"jc password-manager folders groups":          ClassReadOnly,
	"jc password-manager folders list":            ClassReadOnly,
	"jc password-manager folders users":           ClassReadOnly,
	"jc password-manager groups list":             ClassReadOnly,
	"jc password-manager items":                   ClassReadOnly,
	"jc password-manager overview":                ClassReadOnly,
	"jc password-manager policies company":        ClassReadOnly,
	"jc password-manager policies folders":        ClassReadOnly,
	"jc password-manager users folders":           ClassReadOnly,
	"jc password-manager users get":               ClassReadOnly,
	"jc password-manager users items":             ClassReadOnly,
	"jc password-manager users list":              ClassReadOnly,
	// Access Certification: the read-only half; see internal/accesscert.
	"jc access-cert admin-queue":       ClassReadOnly,
	"jc access-cert campaigns get":     ClassReadOnly,
	"jc access-cert campaigns list":    ClassReadOnly,
	"jc access-cert runs audit-report": ClassReadOnly,
	"jc access-cert runs get":          ClassReadOnly,
	"jc access-cert runs items":        ClassReadOnly,
	"jc access-cert runs list":         ClassReadOnly,
	"jc access-cert settings get":      ClassReadOnly,

	// privileged-access — no command reads a secret or creates/edits a credential.
	"jc privileged-access status":                     ClassReadOnly,
	"jc privileged-access dashboard":                  ClassReadOnly,
	"jc privileged-access users list":                 ClassReadOnly,
	"jc privileged-access tags list":                  ClassReadOnly,
	"jc privileged-access groups list":                ClassReadOnly,
	"jc privileged-access servers list":               ClassReadOnly,
	"jc privileged-access servers get":                ClassReadOnly,
	"jc privileged-access databases list":             ClassReadOnly,
	"jc privileged-access databases get":              ClassReadOnly,
	"jc privileged-access websites list":              ClassReadOnly,
	"jc privileged-access websites get":               ClassReadOnly,
	"jc privileged-access credentials list":           ClassReadOnly,
	"jc privileged-access credentials get":            ClassReadOnly,
	"jc privileged-access credentials managers":       ClassReadOnly,
	"jc privileged-access credentials history":        ClassReadOnly,
	"jc privileged-access credentials linked-servers": ClassReadOnly,
	"jc privileged-access blocking-rules list":        ClassReadOnly,
	"jc privileged-access blocking-rules get":         ClassReadOnly,
	"jc privileged-access connectors list":            ClassReadOnly,
	"jc privileged-access connectors versions":        ClassReadOnly,
	"jc privileged-access connections list":           ClassReadOnly,
	"jc privileged-access connections status":         ClassReadOnly,
	"jc privileged-access resource-managers list":     ClassReadOnly,
	"jc privileged-access servers create":             ClassMutating,
	"jc privileged-access servers update":             ClassMutating,
	"jc privileged-access servers delete":             ClassDestructive,
	"jc privileged-access servers archive":            ClassMutating,
	"jc privileged-access servers unarchive":          ClassMutating,
	"jc privileged-access servers clone":              ClassMutating,
	"jc privileged-access databases create":           ClassMutating,
	"jc privileged-access databases update":           ClassMutating,
	"jc privileged-access databases delete":           ClassDestructive,
	"jc privileged-access databases archive":          ClassMutating,
	"jc privileged-access databases unarchive":        ClassMutating,
	"jc privileged-access databases clone":            ClassMutating,
	"jc privileged-access websites create":            ClassMutating,
	"jc privileged-access websites update":            ClassMutating,
	"jc privileged-access websites delete":            ClassDestructive,
	"jc privileged-access websites archive":           ClassMutating,
	"jc privileged-access websites unarchive":         ClassMutating,
	"jc privileged-access websites clone":             ClassMutating,
	"jc privileged-access credentials delete":         ClassDestructive,
	"jc privileged-access credentials archive":        ClassMutating,
	"jc privileged-access credentials unarchive":      ClassMutating,
	"jc privileged-access credentials clone":          ClassDestructive,
	"jc privileged-access blocking-rules update":      ClassMutating,
	"jc privileged-access blocking-rules delete":      ClassDestructive,
	// Workday: only the two verified reads exist; see internal/workday.
	"jc workday get":  ClassReadOnly,
	"jc workday list": ClassReadOnly,

	"jc workflows health":   ClassReadOnly,
	"jc workflows lint":     ClassReadOnly,
	"jc workflows validate": ClassReadOnly,
	"jc workflows explain":  ClassReadOnly,
	"jc workflows create":   ClassMutating,
	"jc workflows update":   ClassMutating,
	"jc workflows delete":   ClassDestructive,
	"jc workflows trigger":  ClassDestructive,

	// password-policies — org password requirements (KLA-485). delete is
	// destructive: removing a policy silently re-governs everyone it covered
	// under whatever policy applies next. set-precedence only reorders
	// existing policies, so it is mutating rather than destructive.
	"jc password-policies list":           ClassReadOnly,
	"jc password-policies get":            ClassReadOnly,
	"jc password-policies for-user":       ClassReadOnly,
	"jc password-policies for-group":      ClassReadOnly,
	"jc password-policies create":         ClassMutating,
	"jc password-policies update":         ClassMutating,
	"jc password-policies set-precedence": ClassMutating,
	"jc password-policies delete":         ClassDestructive,

	// directories — unified read-only view of all directory
	// integrations (incl. OAuth health).
	"jc directories list": ClassReadOnly,

	// doctor — health probe; local + read-only.
	"jc doctor": ClassInternal,

	// duo — MFA integration + Duo apps.
	"jc duo app-create": ClassMutating,
	"jc duo app-delete": ClassDestructive,
	"jc duo app-get":    ClassReadOnly,
	"jc duo apps":       ClassReadOnly,
	"jc duo create":     ClassMutating,
	"jc duo delete":     ClassDestructive,
	"jc duo get":        ClassReadOnly,
	"jc duo list":       ClassReadOnly,

	// explain — describes a command; doesn't run it.
	"jc explain": ClassInternal,

	// graph — bind/unbind associations across resources.
	"jc graph bind":     ClassMutating,
	"jc graph traverse": ClassReadOnly,
	"jc graph unbind":   ClassDestructive,

	// groups — user/device group mgmt + per-type subcommands.
	"jc groups add-member":    ClassMutating,
	"jc groups device create": ClassMutating,
	"jc groups device delete": ClassDestructive,
	"jc groups device get":    ClassReadOnly,
	"jc groups device list":   ClassReadOnly,
	"jc groups device update": ClassMutating,
	"jc groups remove-member": ClassDestructive,
	"jc groups user create":   ClassMutating,
	"jc groups user delete":   ClassDestructive,
	"jc groups user get":      ClassReadOnly,
	"jc groups user list":     ClassReadOnly,
	"jc groups user update":   ClassMutating,

	// gsuite — G Suite directory integration.
	"jc gsuite get":               ClassReadOnly,
	"jc gsuite import-users":      ClassMutating, // imports users into JC
	"jc gsuite list":              ClassReadOnly,
	"jc gsuite translation-rules": ClassReadOnly,

	// identity-providers — SAML/OIDC IdP lifecycle.
	"jc identity-providers create": ClassMutating,
	"jc identity-providers delete": ClassDestructive,
	"jc identity-providers get":    ClassReadOnly,
	"jc identity-providers list":   ClassReadOnly,
	"jc identity-providers update": ClassMutating,

	// insights — Directory Insights queries. Read-only.
	"jc insights count":                  ClassReadOnly,
	"jc insights distinct":               ClassReadOnly,
	"jc insights query":                  ClassReadOnly,
	"jc insights run":                    ClassReadOnly, // runs a saved query
	"jc insights save":                   ClassMutating, // persists a query def to JC
	"jc insights saved":                  ClassReadOnly,
	"jc insights interval":               ClassReadOnly,
	"jc insights reports list":           ClassReadOnly,
	"jc insights reports request":        ClassMutating, // starts a background report job
	"jc insights reports download":       ClassReadOnly,
	"jc siem events":                     ClassReadOnly,
	"jc siem test":                       ClassReadOnly, // POST, but only checks reachability
	"jc email-subscriptions list":        ClassReadOnly,
	"jc email-subscriptions subscribe":   ClassMutating,
	"jc email-subscriptions unsubscribe": ClassMutating,
	"jc gcep config":                     ClassReadOnly,
	"jc gcep device-state":               ClassReadOnly,

	// roles — RBAC scope sets (V2).
	"jc roles list":   ClassReadOnly,
	"jc roles get":    ClassReadOnly,
	"jc roles create": ClassMutating,
	"jc roles update": ClassMutating,
	"jc roles delete": ClassDestructive,

	// saved-views — console list column/filter/sort presets (V2).
	"jc saved-views list":   ClassReadOnly,
	"jc saved-views get":    ClassReadOnly,
	"jc saved-views create": ClassMutating,
	"jc saved-views update": ClassMutating,
	"jc saved-views delete": ClassDestructive,

	// service-accounts — API credentials for automation (V2).
	"jc service-accounts list":   ClassReadOnly,
	"jc service-accounts get":    ClassReadOnly,
	"jc service-accounts create": ClassMutating,
	"jc service-accounts delete": ClassDestructive,
	"jc service-accounts rotate": ClassMutating,
	"jc service-accounts revoke": ClassDestructive,

	// iplists — allow/deny lists for auth policies.
	"jc iplists create": ClassMutating,
	"jc iplists delete": ClassDestructive,
	"jc iplists get":    ClassReadOnly,
	"jc iplists list":   ClassReadOnly,
	"jc iplists update": ClassMutating,

	// ldap — LDAP directory integration + samba domain mgmt.
	"jc ldap create":              ClassMutating,
	"jc ldap delete":              ClassDestructive,
	"jc ldap get":                 ClassReadOnly,
	"jc ldap list":                ClassReadOnly,
	"jc ldap samba-domain-create": ClassMutating,
	"jc ldap samba-domain-delete": ClassDestructive,
	"jc ldap samba-domain-get":    ClassReadOnly,
	"jc ldap samba-domain-update": ClassMutating,
	"jc ldap samba-domains":       ClassReadOnly,
	"jc ldap update":              ClassMutating,

	// mcp — MCP server launcher + tool list.
	"jc mcp serve": ClassInternal, // runs the server; doesn't itself call JC
	"jc mcp tools": ClassInternal, // lists registered tools

	// multi — fans an arbitrary inner command across profiles; classed
	// by worst-case capability (the inner command can be destructive),
	// same rationale as recipe run / bulk. Its own --allow-destructive
	// gate consults this map for the inner leaf.
	"jc multi": ClassDestructive,

	// notification-channels — alert delivery targets (webhook/email/slack, V2).
	"jc notification-channels list":   ClassReadOnly,
	"jc notification-channels get":    ClassReadOnly,
	"jc notification-channels create": ClassMutating,
	"jc notification-channels update": ClassMutating,
	"jc notification-channels delete": ClassDestructive,

	// office365 — O365 directory integration.
	"jc office365 get":               ClassReadOnly,
	"jc office365 import-users":      ClassMutating,
	"jc office365 list":              ClassReadOnly,
	"jc office365 translation-rules": ClassReadOnly,

	// org — organization metadata + settings.
	"jc org features get":  ClassReadOnly,
	"jc org features list": ClassReadOnly,
	"jc org get":           ClassReadOnly,
	"jc org list":          ClassReadOnly,
	"jc org settings":      ClassReadOnly, // GET /organizations/{id}; writes are `org update`
	"jc org update":        ClassMutating,

	// policies — JC policy lifecycle.
	"jc policies create":  ClassMutating,
	"jc policies delete":  ClassDestructive,
	"jc policies get":     ClassReadOnly,
	"jc policies list":    ClassReadOnly,
	"jc policies results": ClassReadOnly,
	"jc policies update":  ClassMutating,

	// policy-groups — bundling policies for assignment.
	"jc policy-groups create": ClassMutating,
	"jc policy-groups delete": ClassDestructive,
	"jc policy-groups get":    ClassReadOnly,
	"jc policy-groups list":   ClassReadOnly,
	"jc policy-groups update": ClassMutating,

	// policy-templates — read-only catalog.
	"jc policy-templates get":  ClassReadOnly,
	"jc policy-templates list": ClassReadOnly,

	// radius — RADIUS server lifecycle.
	"jc radius create": ClassMutating,
	"jc radius delete": ClassDestructive,
	"jc radius get":    ClassReadOnly,
	"jc radius list":   ClassReadOnly,
	"jc radius update": ClassMutating,

	// recipe — recipe authoring (local) + execution (variable impact).
	"jc recipe create":   ClassInternal,    // local YAML scaffold
	"jc recipe export":   ClassInternal,    // writes a yaml file
	"jc recipe import":   ClassInternal,    // pulls a yaml file
	"jc recipe list":     ClassInternal,    // catalog of recipes
	"jc recipe run":      ClassDestructive, // executes a recipe; can include deletes
	"jc recipe show":     ClassInternal,
	"jc recipe validate": ClassInternal,

	// saas-management — SaaS app discovery + license mgmt.
	"jc saas-management account-delete": ClassDestructive,
	"jc saas-management account-get":    ClassReadOnly,
	"jc saas-management accounts":       ClassReadOnly,
	"jc saas-management catalog-get":    ClassReadOnly,
	"jc saas-management create":         ClassMutating,
	"jc saas-management delete":         ClassDestructive,
	"jc saas-management get":            ClassReadOnly,
	"jc saas-management licenses":       ClassReadOnly,
	"jc saas-management list":           ClassReadOnly,
	"jc saas-management update":         ClassMutating,
	"jc saas-management usage":          ClassReadOnly,

	// schema — machine-readable CLI schema; local introspection.
	"jc schema commands":  ClassInternal,
	"jc schema resources": ClassInternal,

	// setup — interactive bootstrap; local.
	"jc setup": ClassInternal,

	// software — software/license records.
	"jc software associations":    ClassReadOnly,
	"jc software create":          ClassMutating,
	"jc software delete":          ClassDestructive,
	"jc software get":             ClassReadOnly,
	"jc software list":            ClassReadOnly,
	"jc software reclaim-license": ClassMutating,
	"jc software statuses":        ClassReadOnly,
	"jc software update":          ClassMutating,

	// system-insights — read-only osquery view.
	"jc system-insights list":   ClassReadOnly,
	"jc system-insights tables": ClassReadOnly,

	// tui — interactive launcher; runs whatever the user picks.
	"jc tui": ClassDestructive,

	// user-states — scheduled suspend/reactivate.
	"jc user-states create": ClassMutating,
	"jc user-states delete": ClassDestructive,
	"jc user-states get":    ClassReadOnly,
	"jc user-states list":   ClassReadOnly,

	// users — user lifecycle + SSH keys.
	"jc users create":         ClassMutating,
	"jc users delete":         ClassDestructive,
	"jc users groups":         ClassReadOnly,
	"jc users get":            ClassReadOnly,
	"jc users list":           ClassReadOnly,
	"jc users lock":           ClassDestructive,
	"jc users reset-mfa":      ClassMutating,
	"jc users reset-password": ClassMutating,
	"jc users search":         ClassReadOnly,
	"jc users ssh-key-add":    ClassMutating,
	"jc users ssh-key-delete": ClassDestructive,
	"jc users ssh-keys":       ClassReadOnly,
	"jc users unlock":         ClassMutating,
	"jc users update":         ClassMutating,

	// version — prints build info.
	"jc version": ClassInternal,

	// windows-mdm — create-policy leaves POST /policies (reversible
	// via policy delete). csp list/show are pure reads, classed
	// read-only to match the apple-mdm payloads list/show precedent
	// (CodeRabbit PR #65 review); template/update stay internal
	// because they write local files (settings-file / cache).
	"jc windows-mdm csp list":               ClassReadOnly,
	"jc windows-mdm csp show":               ClassReadOnly,
	"jc windows-mdm csp template":           ClassInternal,
	"jc windows-mdm csp update":             ClassInternal,
	"jc windows-mdm oma-uri create-policy":  ClassMutating,
	"jc windows-mdm registry create-policy": ClassMutating,
}
