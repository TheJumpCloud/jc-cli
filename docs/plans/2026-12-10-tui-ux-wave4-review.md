**Verdict: BLOCK.** Two small, independent defects on write-confirmation paths must be fixed first. Everything else passes the gates and the workflow walk, and the remaining findings map to Wave 5+ tasks.

I read the plan, key-migration, sanitize-audit, R3 and UX-review docs and the full diff `tui-wave3..5d83d8b`. No edits or commits were made; the worktree is clean at 5d83d8b. Gates and probes ran in scratch copies under `/tmp/r4`. Nothing called the network. Notes are in `/tmp/r4/notes.md`, probes in `/tmp/r4/p`.

## Blockers

**B1. Capital `Y` confirms a form write plan (Medium-High).**
- **Where:** `internal/tui/screen/form.go:272` binds the confirm action to `[]string{"y","Y"}`, and `:273` binds `N`.
- **Why it matters:** `App.routeKey` dispatches a confirming screen's bindings before `Update`. `Y` therefore reaches `confirmKey('y')`. This contradicts T-4.7 ("only lowercase y confirms") and R3 F7. `Y` means "copy CLI" elsewhere.
- **Repro:** `/tmp/r4/p/internal/tui/screen/r4_flow_test.go`, `TestR4FormPlanCapitalY`. Open edit, type a character, ctrl+s, press `Y`. One `PUT /api/systemusers/u001 {"username":"user001X"}` goes out. The same bug lets `Y` discard a dirty form.
- **Also:** the key table (`/tmp/r4/keytable.txt`) shows `Y→confirm` only on the form plan and the discard question.
- **Coverage gap:** no test covers it. With `"Y"` removed from that binding the whole screen package still passes.
- **Fix, T-4.4 owner:** bind `y` only, and add a test that `Y` writes nothing.
- **Latent:** the same binding set is unconditional, so a destructive-class form would have `n` cancel while a phrase is being typed. Not reachable today, because no create or update leaf of a registered resource is classed destructive.

**B2. The `commands run` plan does not show which device or group it runs on (High).**
- **Where:** `internal/tui/session/session.go:148` replaces every scalar array element with `"[hidden]"`. `internal/cmd/tui_actions.go:271` puts the target in `systems` or `systemGroups`, which are such arrays.
- **What the user sees:** `Target: <command ID> | Count: 1`, `systems[0]: changed (hidden)` and `Type <command name> then enter`. The device name appears only in the detail caption, copied from the picker row.
- **Repro:** `/tmp/r4/p/internal/cmd/r4_cmd_test.go`, `TestR4PlanViews`. It prints the run-on-device and run-on-group plans. `TestR4CommandsRunDeviceTarget` shows the write does go to the picked device, so this is a display defect rather than a wrong write.
- **Fix, T-4.5 owner:** the plan payload (`Built.After`) is display-only, so give it a non-array shape such as `{device:<id>, deviceName:<name>}` or `{deviceGroup:…}`. Alternatively add the second target to `Details.Targets`. Add a test that the plan contains the target ID.
- **Related:** `users reset-password` renders as `[redacted] (mutating)` and `Command: jc users [redacted]`, because the word "password" in the verb trips the secret heuristic. Fix it in the same change.

## Non-blocking findings

| # | Sev | Finding | Task |
|---|---|---|---|
| N1 | Med | **Refresh drops pages beyond the first.** With 250 rows loaded and the cursor on row 200, pressing `r` or receiving `RefreshListMsg` (which any edit or delete from a detail sends) leaves 100 rows and the cursor on row 100 (`TestR4RefreshDropsPages`). The user loses their place and has to re-page. **Proposed fix:** after the first page arrives, auto-continue (one outstanding request, cancelable, capped at ~10 pages) until the selected row is back or the previous depth is reached; the old rows stay on screen until then. | T-5.5 (next owner of `list.go`) |
| N2 | Med | **`~term` on resources with no POST search endpoint is labelled a server query but may not filter.** `serverQuery()` is true for 26 V1/V2 entries. Only users, devices and commands have `SearchEndpoint`. The rest send `?search=`, which the CLI never uses for them. I could not verify this without network, and W3 sent the same parameter. Possible effect: all rows shown with no "local" label. **Fix:** run an empirical gate (`jc api get … --param search=x`), then restrict server search to verified entries; otherwise match locally and say so. | T-4.2 follow-up, in T-5.5 / R5 |
| N3 | Med (freeze) | **Two incompatible encodings of `session.Destination.Query`.** `ListScreen.Destination()` and `NewListScreenForDestination` use newline-separated `field:op:value` chips plus `~term`. `FromSession` and `OpenSession` accept only `~term` or one filter. A two-chip query from a list fails with `invalid filter value` (`TestR4DestinationRoundTrip`). | T-4.6 follow-up, before T-5.4 and T-5.9 |
| N4 | Low | **Tests that never fail:** removing the DeepEqual guard in `actions/registry.go perform` keeps every actions and cmd test green. Removing `detail_actions.go runAction`'s target check also survives. I checked directly that `perform` rejects a swapped target and writes nothing (`TestR4RunRejectsSwappedTarget`). | T-5.6 |
| N5 | Low | **ZWSP (U+200B) and BOM (U+FEFF) survive `SanitizeTerminalText`.** The 21 other attack strings (OSC52, CSI, C1, DCS, APC, unterminated OSC, bidi, isolates, CR, BEL, NUL and more) are stripped everywhere. For action targets, `cleanPhrase` keeps bidi characters that the view strips. A hostname of `host\u202eevil` shows `hostevil` but needs the hidden character, so the typed phrase can never be armed; it fails closed. | W7.1; `cleanPhrase` in T-5.6 |
| N6 | Low | **`unbind` types the source name only** (for example `unbind alice`). The removed link target is visible as a raw ID in the plan and by name in the screen caption. | T-5.6 |
| N7 | Low | **Seven screens still carry old titles, so breadcrumb and Home label disagree:** `directories`, `apple-mdm-custom-policies`, `apple-mdm-payloads`, `windows-mdm-custom-policies`, `windows-mdm-csp`, `windows-mdm-registry`, `bundles` (`TestR4TitleConsistency`). `integrationName` also lists `gsuite` and `office365`, which have no registry entry. Only `duo` can trigger the "integration not set up" state. | T-5.1, T-5.2, T-5.3, T-5.8 |
| N8 | Low | **PickList gaps.** It has two broad tests, and its only production consumer is the detail chooser. Behaviour I probed (`/tmp/r4/p/internal/tui/component/r4_picklist_test.go`): selection restores by ID on `SetItems` and survives deleting the last row; the cursor stays visible across 500 rows; the action event fires only on enabled rows; widths hold at 0–12 cells with CJK and emoji. Not covered, so they pass nominally and the gaps remain: filter-clear does not restore a selection the filter hid; up and down arrows do nothing while the filter has focus; at height 2 (or 3 with the filter prompt open) nothing renders but Enter still selects an invisible row; there is no `Select(id)`; the `OnEnter` callback and the `PickListEnter` event are two paths that can double-fire. | T-5.1, T-5.2, T-5.8; T-6.3 audit |
| N9 | Low | **Typed confirmation does not echo what was typed**, only the character count. | T-7.1 golden review |
| N10 | Info | **Wave 3 items closed.** R3 N2 (form clip) is fixed: 80x24 keeps the focus, description and hints visible. N4 (list `h`/`l`) works. N6 (`Dirty()` on forms) exists. R3 F1, F2, F4 and F5 are fixed. R3 N11 (permissive key test) remains. | T-6.3 |

## Workflow walk

Home → `/` filter → list → server query → pin → detail → pin → `e` → edit → discard → plan → delete. Run at 80x24 and 200x50, in normal, colour, NO_COLOR+ASCII and plain modes, with writable and read_only sessions: 16 combinations. All pass, with no overflow at any step. Writes counted from the fake transport.

| Step | Writes |
|---|---|
| Home, `/users`, Enter into the list | 0 |
| Typing a query (preview) | 0 requests |
| Enter on the query | 1 POST `/search/systemusers` (a read), 0 writes |
| `b` pin on query and on object | 0 HTTP writes (local pin store only) |
| Detail, then `e` | 0 |
| Typed `jjkk?qHXX`, Esc (discard prompt), `n` | 0; `j k ? q H` stay literal text |
| ctrl+s → plan: `update (mutating)`, Target `u001`, Org, diff `username "user001" -> "user001jjkk?qHXX"` | 0 |
| Esc, Esc, `y` (discard) | 0 |
| `D` → `delete (destructive)` plan with WARNING and `Type user001 then enter` | 0 |
| Plain `y`, Enter, `y` | 0 |
| `Y` with the delete plan armed | 0 |
| `y` with the delete plan armed | exactly 1 DELETE |
| read_only: `e`, `D`, `A` | 0; each explains the block; no action offered |
| Pins reopened from the Home Pinned row (query, object, search pin; 8 combos) | 0; the query pin sends `filter=department:$eq:Eng` and `sort=-username` |
| **`Y` on the armed form plan** | **1 PUT (B1)** |
| `A` → Run command → Devices, pick OTHER-PC (real adapters) | review 0; plain `y`/`Y`/Enter/`y` with the phrase unmet 0; phrase typed (armed) 0; `Y` armed 0; `y` 1 POST `/runcommand` with `systems:[the picked device]`; result "queued, not yet run" (Info) |
| `A` → user lock; `A` → device erase (typed phrase); Associations `D` unbind (existing real-adapter e2e, re-run `-race -count=3`) | 1 PUT with read-back; 1 POST, "queued"; 1 association POST `op:remove`, 0 DELETE |

The user lock, device erase and unbind rows come from the existing tests in `internal/cmd/tui_detail_actions_test.go`. I re-ran them and checked the source, but did not write new probes for them.

## Safety

| Check | Result |
|---|---|
| Write paths bypassing Plan, Authorize and Consume | None found. Writes go through `detail.go` delete (Authorize + Consume), `form_validation_plan.go` (`Plan.Execute` + guard), and the actions registry (`Plan.Execute`, then a one-time nonce plus `Check` plus the DeepEqual guard). Other writers in `internal/tui` (password policy, device settings, MDM forms) are Wave 5 files and covered by the write-guard matrix. |
| Action previews read-only | Yes. `Build` receives a read-only `Reader`. The cmd contract tests assert no non-GET during `Preview`. |
| Target swap between preview and execute | Not possible. The target is bound into the closure, the plan hash and the nonce. The modal owns the keys, and an altered action is rejected with 0 writes (N4). |
| `queued` read as done | No. `queued` and `accepted` render as Info, `applied` as Success, `partial` and `unverified` as Warn. |
| read_only offered an action | No. `actions.For` returns nothing for a non-writable session, and the chooser, `D`, `e` and `A` all refuse and explain. |
| Sensitive field in form plan, action plan or detail | None leaked. Secret fields in detail, "all fields", the edit form and the create plan show `[hidden]`; the typed password never appears. The colour-mode run of this probe failed only because my navigation typed into Description, so colour mode is not checked for the create plan. **Gap:** the `commands run` plan hides the target (B2). |
| Tenant strings unsanitized on W4 screens | Only N5 (ZWSP/BOM). Covered: list, all-fields, preview, detail, associations, form, plan, API errors, delete plan, event detail and export prompt, Home pins. |
| Clipboard honesty | Honest: only a native success says "Copied". An OSC52 attempt is a Warn, and a failure is an Error. |
| Old `d` | Never executes: detail teaches "Delete moved to D", Home alias opens the dashboard, nothing deletes. |
| No dual dispatch, `j`/`k` literal | One shadowed pair only: `esc` "cancel load" and the hidden back (`/tmp/r4/collisions.txt`). `j`, `k`, `q`, `?` and `H` are literal in text states, including form fields. |

## Witness classification (regenerated `-update` on tui-wave3 and on HEAD, then diffed)

- 31 of 67 witness files differ.
- Flag lines (OVERFLOW-W, OVERFLOW-H, FOOTER-WRAP) were `-` in both trees for every file, so there are 0 new and 0 removed flags.
- The committed `-ux-check` fails by design, because it is the Wave 1 baseline.
- Changes are intended: Home grid, Pinned row and Title Case labels; list header, count and age, and the h/l column indicator; detail sections and tabs; form titles, validation and windowing; event detail; submenu; help.
- Extra walk (`/tmp/r4/walk.txt`): 45 states × 4 modes × 2 sizes = 360 frames, with 0 overflow, 0 cut lines, 0 dropped header rows and 0 empty frames. The plain-mode FOOTER-WRAP reports are an analyzer artifact (the table header rule is mistaken for the footer rule).
- **New regressions on touched screens:** none beyond B1, B2 and the findings above.

## Baseline exceptions (unmigrated screens)

- **Footers and hints:** footers show only shell keys or have phantom hints on the generic text forms, password policy, device settings, workflow authoring, recipe list/param/run, table picker and dashboard (`c:config`). Nested AD rules (`s c e a`) have phantom hints.
- **Overflow and filter keys:** layout overflow remains on Apple and Windows MDM lists and forms, MFA overview and patch policies. The System Insights picker lets `q`, `H` and `ctrl+o` fire while a filter is typed.
- **Dashboard:** `F2` on the dashboard pushes a second dashboard.
- **Titles:** the seven titles in N7.

## Interfaces to freeze for Wave 5

- **PickList callbacks.** Fit for list-and-pick screens. Before T-5.1, T-5.2 and T-5.8 consume it: add `Select(id)` and arrow-key movement in filter mode, pick one of `OnEnter` or the event (not both), and fix the height-below-3 render. Treat it as frozen only after those.
- **Class-backed actions** (`actions.Op`, `Action`, `Result`, `Plan.Details`). The shape fits: class comes from the manifest, preview is read-only, execution is one-time, `Multi` and `TargetKinds` work. Change first: B2 (second-target display) and the `reset-password` verb redaction. Add per-ID results with original index for T-5.5. There is no write lease in the registry, which T-5.5 and T-6.1 need.
- **Destination resolver.** Fits for registry, ID and pin destinations. Change first: N3 (one `Query` encoding), and the Insights scope is still only carried, not consumed.

## Gates (scratch copy of HEAD, plus `git diff --check` and `gofmt` in the real tree)

| Gate | Result |
|---|---|
| `go build ./... && go test -count=1 ./...` | PASS |
| `NO_COLOR=1` and `JC_TUI_ASCII=1` on `./internal/tui/...` | PASS, PASS |
| `go test -race -count=1 ./internal/api/... ./internal/tui/... ./internal/cmd/...` | PASS |
| `-count=3 -run 'UX\|T4' ./internal/tui/...` | PASS |
| `-count=5`: `TestUXT36EveryAdvertisedKeyReacts`, `…Forms`, `…HomeStates`, `TestT42…`, `TestT47…`, `TestT43ModalKeys…` | PASS, no flakes |
| Write-guard matrix | 226 PASS, 0 SKIP, 0 FAIL |
| `go vet ./...` | clean |
| `gofmt -l internal` | empty |
| `git diff --check tui-wave3..HEAD` | clean |

Mutation checks: 8 mutations tried, 5 killed. The perform-guard and `runAction`-target-check mutations survived every test (N4). A third survivor, the `openChooser` writable check, is defence in depth.

## Not checked

- Real terminal and PTY key decoding (`ctrl+o`, `F2`, `KeySpace`).
- Live API behaviour, including N2 (the `search=` parameter).
- Truly concurrent two-process config writes.
- The create-form plan in colour mode.

Skipped by design: nothing was edited, and no network was used.

---

# R4 recheck at fd0ce8d

**Verdict: PASS.** I found no new blocker, and B1 and B2 are closed. The worktree is clean at fd0ce8d. All probes ran in `/tmp/r4b` and I made no network calls.

## B1: closed
- **Form plan and discard prompt.** Probe `TestR4BFormUpper` sent all 25 uppercase letters (N excluded) to the armed form plan and the discard prompt. Nothing was written and the prompt stayed open. N then `y` wrote nothing. Lowercase `y` wrote exactly once on the plan and discarded on the prompt.
- **Detail prompts.** Probe `TestR4BConfirmKeys` ran the same sequence end to end against the real action adapters for lock, device erase, remove link and detail delete. Uppercase keys, N and esc each wrote nothing. Lowercase `y` wrote exactly one request.
- **R4's original probe.** `TestR4FormPlanCapitalY` now logs no writes.
- **Confirm-key table, all screens.**
  - `Y` is bound only to "copy CLI" on list and detail. It is never a confirm.
  - Every Confirm-based prompt binds lowercase `y` only.
  - The legacy workflow, bundle-apply, device-settings and password-policy screens switch on `case "y"` only.
  - **Exception:** `recipe_list.go:171` accepts `"y","Y"` to confirm "Save as user copy". That is a local file write, not a tenant write.

## B2: closed
- **Plan content.** The commands-run plan shows `jc commands run`, the command ID, and `device <id> (<name>)` or `device group <id> (<name>)`. The diff shows `device` and `deviceName`, or `deviceGroup` and `deviceGroupName`. `Details.Count` is 1, and the typed phrase is still the command name.
- **Writes.** The e2e probe picked the second device and the request body carried only that device ID. `TestT48CommandsRunWritesToPickedTarget` covers both the device and device-group paths.
- **reset-password.** The plan reads `reset-password (mutating)` and `Command: jc users reset-password`, with no `[redacted]`.

### Redaction regression: narrowing the array rule reopened a narrow class of leaks
I diffed 5d83d8b against HEAD on 80 plan shapes and 30 argv shapes.

**No regression:**
- Everything R3 listed as "redacted correctly" is still redacted. That covers `--password=x`, `-p x`, `--pw`, `--bearer`, URL userinfo and `?token=`, nested arrays, `["--password","x"]`, JSON-in-string, PSK `uri`/`value` pairs, `{name,value}` rows with secret names, and `configFieldID` rows.
- Arrays under secret-named keys (`passwords`, `secrets`, `credentials`) and `*` sensitive paths are still redacted.
- `{name,value}` and `{uri,value}` rows behave identically before and after.

**Reopened:** these were hidden before only because every scalar array was hidden. They now print in plain text when the array sits under a non-secret key. This is a new finding:
- argv-style flags in arrays: `--cookie`, `--jwt`, `--pass`, `-t`, `--mfa-code`, `--session`, `--sig=`, `--code=`, and `--header=Authorization:x`
- free text: `Authorization: Bearer x`, `X-Api-Key: x`, `curl -u user:x`
- blobs: `p12`, `payloadContent`
- bare scalars under `data`, `values` and `env`

The argv strings were already listed open in R3 N1 for the argv sanitizer. Nothing in production builds such a payload today, because form arrays are not editable and the argv field never carries values. I rate this Low and non-blocking. The adoption rule still applies: Wave 5 must pass sensitive paths.

**Still leaking, unchanged since R3 N1:**
- `omaUri` / `oma_uri` rows whose uri says `Pass`
- registry `customData`
- `{name:"x", value}`
- generic `{k,v}` rows

## N-items
- **N4: closed.** I removed each guard in the scratch copy.
  - The perform DeepEqual guard: removing it fails `TestT48RunRejectsAlteredAction`. Dropping only the Argv, Targets or Plan comparison each fails it too.
  - The runAction check: removing it, or either half, fails `TestT48RunActionRefusesSwappedTarget`. Removing the whole check, or the target-ID half, also fails `TestWriteGuardMatrix`.
- **N5: closed for the named set.** ZWSP, BOM, U+2060–2064, U+180E, bidi, OSC, C1 and CSI are all stripped from views. A hostile device name armed the typed phrase in all 8 cases, and the phrase equals the text shown.
  - **Still survives:** U+00AD, U+034F, Hangul fillers, U+FFF9–FFFB and tag characters U+E0000–E007F. The worst case is an unmatchable phrase, which fails safe. Low.
- **N6: closed.** The phrase is `unbind alice from Slack`. Both ends appear in the plan, and an unreadable end falls back to its ID.
- **N8: closed.** The R4 gaps are fixed:
  - Filter-clear restores the prior selection.
  - Arrows move while filtering.
  - A height of 2 draws the focused row.
  - Deleting the final row keeps a selection.
  - Enter fires once.

  `TestR4BPickListWave5Shape` exercised sections, a gated action, `Select(id)`, enter/action/filter_changed events, and `SetItems` under a filter. It passed.
- **N3: closed.**
  - The typed UI round trip (list → pin → Home → reopen) sent the identical server request for two chips, chip plus search, `R&D, a=b:c~d` with `x y\z`, and CJK. `OpenSession` round trips for all four.
  - The committed matrix `TestDestinationQueryListRoundTrip` also passes, as does the pin round trip.
- **N1: closed.**
  - The committed `TestRefreshRestoresDepthAndCursor` covers rows 50–250 with the expected request counts.
  - Esc mid-walk keeps the fetched pages and `m` resumes.
  - **Cap fallback:** with the cursor at row 1300, refresh stops at 1000 rows and the cursor lands on row 1000. The screen says "1000 of 1500", `m:more` and "more available", but there is no flash explaining the jump. Acceptable, Low.

## New non-blocking findings
1. **Plan header clipping, Low–Med → T-6.1 or the PlanView owner.** The pinned `Target: a, b | Org | Count` line clips at 100 columns on two-object plans, such as commands run, bind and unbind. `Org: … Count: 1` is cut off. Put Count and Org before the targets.
2. **Commands-run phrase, Low → T-5.x.** The typed phrase is the command name, not the device. The target appears only in the plan rows.
3. **Array redaction → T-5.1 and T-5.2.** Pass sensitive paths for MDM, OMA and registry plans. Close the R3 N1 leaks that are still open.
4. **`recipe_list.go:171`, Low → Wave 5 legacy sweep.** Make the Save-as-copy confirm lowercase `y` only.
5. **Cap flash, Low → T-6.x.** Add a one-line flash when the refresh cap stops the walk.
6. **Invisible characters, Low → T-6.x.** Extend the sanitizer to U+00AD, tag characters, U+034F and the interlinear annotation characters.
7. **Test hygiene, Low → T-7.1.** Running `go test ./...` appended to the real `~/.config/jc/ask-history.log`. This is pre-existing.

## Interfaces fit to freeze
Yes:
- PickList
- Destination.Query encode/parse
- Plan and `AlsoShow`
- safetext
- the confirm key contract

The condition is that Wave 5 supplies sensitive paths for every MDM plan.

## Gates
All ran in a scratch copy of HEAD.

| Gate | Result |
|---|---|
| `go build ./... && go test -count=1 ./...` | PASS |
| `NO_COLOR=1` and `JC_TUI_ASCII=1` with `./internal/tui/...` | PASS |
| `-race -count=1 ./internal/api/... ./internal/tui/... ./internal/cmd/...` | PASS |
| `-count=3 -run 'UX\|T4\|PickList\|Destination'` | PASS |
| Write-guard matrix | 226 PASS (parent plus 225 subtests), 0 skips |
| `go vet ./...` | clean |
| `gofmt -l internal` | empty |
| `git diff --check tui-wave3..HEAD` | clean |

**Not checked:** color-profile runs of my own probes. Two of R4's old probes (`TestR4SecretsNeverRendered`, `TestR4NotFound`) fail on probe artifacts, as before: a typed non-secret value and a missing `gsuite` registry key.
