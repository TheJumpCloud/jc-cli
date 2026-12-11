# Screen-level unsanitized sinks (T-3.8 audit, at 61eb526)

Use `safe(s)` (internal/tui/screen/t36_bindings.go) on each field before composing/styling. Line numbers are as of 61eb526.

**Audit: tenant data rendered without sanitizing**

Nothing in `internal/tui/screen` calls `SanitizeTerminalText`. The only screen-local sanitizer is `sanitizeTerminalText` at `event_detail.go:28`. It is weak: it misses C1 and bidi controls, DCS/APC/PM/SOS and unterminated OSC, and it keeps `\n` and `\t`. Its only call site is `event_detail.go:125`, and the result is rendered at `:299`. The subagent's list is below; I spot-checked the high-severity lines (`detail.go:516-518`, `:822`, `event_detail.go:329-330`, `mfa_overview.go:227`, `recipe_run.go:495-501`) and they match. The remaining lines are unchecked.

Severity: **H** is tenant-controlled text that can reach the terminal as control sequences, **M** is API error text, server IDs or the fetched Microsoft CSP catalog, **L** is user-authored local files or bidi-only gaps.

**H (tenant data, highest priority for Wave 4):**
- `detail.go:516` (field keys), `:517-518` (all field values via `formatDetailValue` at `:525-561`), `:822` (name and id)
- `event_detail.go:328` (event keys), `:329-330` (event values), `:349` (event_type and timestamp)
- `mfa_overview.go:227` (usernames)
- `directories_list.go:195` (health), `:197`, `:264-266`, `:277` (name and type)
- `patch_policies_list.go:211`, `:332`, `:349`
- `apple_mdm_policies_list.go:385-387`
- `windows_mdm_policies_list.go:390-392`
- `apple_mdm_multi_payload_guard.go:56-57`
- `windows_mdm_oma_uri_form.go:749-750`
- `bundle_status.go:156`, `:158`, `:163`
- `recipe_run.go:495-501` (captured step output)
- `password_policy.go:547` (org name), `:633-642`
- `workflow_authoring.go:752`, `:754`, `:777`

**M (error text, server IDs, MS catalog):**
- Error-text sinks:
  - `detail.go:834`, `:922`
  - `event_detail.go:293`
  - `list.go:558`, `:580`
  - `form.go:555`, `:542`
  - `dashboard.go:1076`
  - `insights_form.go:335`, `:357`
  - `mfa_overview.go:240`
  - `directories_list.go:174`, `:269-270`
  - `patch_policies_list.go:189`, `:338`
  - `apple_mdm_policies_list.go:334`, `:352`
  - `windows_mdm_policies_list.go:338`, `:357`
  - `bundle_apply.go:95`, `:299`, `:311`
  - `bundle_status.go:132`
  - `device_settings.go:423`, `:432`, `:449`
  - `password_policy.go:552`, `:624`
  - `recipe_run.go:454`, `:511`
  - `workflow_authoring.go`: 677, 684, 703, 709, 720-722, 738, 757, 766, 783, 794, 801-803, 810, 814
- Create-response ID and name sinks (all M):
  - `apple_mdm_payloads_authoring.go:554-555`, `:565`
  - `apple_mdm_payloads_form.go:837-838`, `:847`
  - `windows_mdm_oma_uri_form.go:709-710`, `:719`, `:780`, `:782`, `:787`
  - `windows_mdm_registry_form.go:514-515`, `:524`
- Microsoft CSP catalog text (M):
  - `windows_mdm_csp_list.go:302`, `:357-361`
  - `windows_mdm_csp_show.go:101-138`

**L (user-authored files and bidi only):**
- `bundle_detail.go` (32-49, 110), `bundles_list.go:77`, `:88-89`
- `recipe_match.go:245`, `recipe_param.go` (44, 167-198, 227), `recipe_list.go` (336, 412-428)
- `device_settings.go:435`, `password_policy.go` (538, 556, 571, 585)
- bidi-only textinput values and previews in the MDM forms
- bidi-only `detail.go:885`

**Safe:** I checked these files and found no unsanitized tenant text:
- Static or local text: `write_guard.go`, `help.go`, `t26_session.go`, `t36_bindings.go`, `scrollwindow.go`, `recipe_policy.go`, `submenu.go`, `home.go`, `dashboard_config.go`, `table_picker.go`, `cli_equivalent.go`, `recipe_editor.go`.
- Not terminal sinks: `export.go` and `clipboard.go`.
- Embedded Apple catalog: `apple_mdm_payloads_list.go` and `apple_mdm_payloads_show.go`.
- `dashboard.go`, apart from line 1076.
- Go `%q` renderings, which escape controls.

Suggested Wave 4 fix: one shared helper for detail and event field values and for `Error.Render` sinks. I did not check the `bundle`, `recipe` and API packages themselves.

