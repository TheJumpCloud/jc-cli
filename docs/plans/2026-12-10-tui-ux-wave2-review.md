# R2 review: Wave 2 at c3ac1da

**Verdict: BLOCK.** The shell, theme, data and state-component work is sound, and I found no write bypass. Two production regressions in the writer layer need fixing before Wave 3. I made no edits or commits in the worktree. My probes are in `/tmp/r2work` and the logs are in `/tmp/r2`.

## Blockers

**B1. High. Most existing writes are now denied while their hints are still advertised.**
- **Where:** `internal/tui/session/session.go:137` (`allowed` map) and `:157`.
- **What:** The allowlist holds 29 hand-written paths, but screens build the path from the registry key (`jc <entry.Key> <verb>`). Of the 77 create/update/delete verbs in `tui.BuildRegistry()`, only 12 pass `Check` for a writable session. The other 65 are refused: apps, admins, commands, `user-groups`, `device-groups`, ldap, radius, roles and more. Some keys have no CLI path at all (`user-groups` should be `jc groups user …`).
- **Repro:** Probe in `/tmp/r2work/internal/cmd/r2_probe_test.go` (`TestR2AllowlistVsRegistry`). In the TUI with a writable profile, `user-groups` and `apps` list footers show `n:new`. Pressing `n`, filling the form and pressing `ctrl+s` gives `Error: Profile r2prof: Write blocked: action is not allowlisted`. The detail `d` and `E` keys fail the same way. This breaks the invariant that a visible hint does what it says.
- **Fix, T-2.1/T-2.1b owner:** Derive the allowed path and class from the registry key to a canonical CLI path table, not a fixed list. Add a test that walks `BuildRegistry()` × verbs and asserts either `Check` passes or the hint is hidden. Hide `n`, `E` and `d` hints when the path is not authorizable.

**B2. High. Built-in recipes with captured step output half-run.**
- **Where:** `internal/tui/screen/recipe_run.go:236` (`if !matched`), with `Init` at `:171`.
- **What:** `recipe.Plan` renders captures as `<no value>`, and the run guard requires an exact match with the planned command.
- **Repro:** `TestR2RecipeCapturedStepsVsPlan`. For `onboard-user` the plan is `groups add-member Eng --user <no value>`. Step 1 `users create` really runs, then step 2 is blocked with "does not match the confirmed plan". The user is created but never added to the group. `offboarding-audit` is affected the same way. Any user recipe that uses a capture in a later command or `when` will be too.
- **Fix, T-2.1b owner (T-5.3 hardens it):** Do not rely on exact string match for steps that depend on captures. Either refuse the whole run in `Init` when the plan contains unresolved captures, which is the safe minimum. Or match by step index plus command path plus non-captured arguments.

## Non-blocking findings

| # | Sev | Finding | Task |
|---|---|---|---|
| F1 | Med | **Redaction is a name blocklist** (`session.go:126`, `secretKey`). These leak into the form plan preview: `passphrase`, `passcode`, `psk`, `pwd`, `pin`, `otp`, `auth`, `authorization`, `totp_seed`, `salt`, `hash`, `recovery`, `wpa`, webhook URLs, URL userinfo, and command strings. `value` is only hidden when its sibling `name` is secret-named, so OMA-style `{uri,value}` rows leak. The probe is `TestR2Redact`. Redact by schema sensitivity (the form's password field type), not by name. | T-4.4, T-3.2 |
| F2 | Med | **MDM confirm is blind.** The plan is an array, so the preview shows only `[opaque plan hidden]` plus a SHA. The old `renderPreviewBody` for the OMA form is now dead code. The user confirms Apple, OMA and registry policies without seeing any payload field. | T-5.1, T-5.2, T-3.2 |
| F3 | Med | **Recipe plan hides step names and arguments** (`recipe_param.go`, `recipe_run.go:~140`). The user confirms "users delete (step name and arguments hidden)" and cannot see targets. | T-5.3 |
| F4 | Med | **A `read_only` profile cannot run read-only recipes.** `Init` runs `writeGuard` on `jc recipe run` (class destructive), so `mfa-enforcement-check` (`users list …`) is refused with "blocked write". `RecipeStepPolicy` already allows read-only steps, so this branch is unreachable for read-only profiles. Plan mode still works (`TestR2ReadOnlyProfileReadOnlyRecipe`). | T-5.3 |
| F5 | Med | **Legacy cache refills after invalidation** (`fetch/fetch.go:157,206,244,683`). A load that began before `InvalidateResource` still calls `Cache.Set` when it completes. Probe `TestR2LegacyRefillAfterInvalidate`: one stale entry. The new page cache is protected, and `TestR2PageNoRefillAfterInvalidate` passes 200 rounds under `-race`. But no screen uses the page cache yet. | T-4.2/T-4.3/T-5.4 must move to `PageRequest`, or epoch-guard `Cache.Set` |
| F6 | Med | **Profile pinning is not enforced.** (a) `session.New` does not check that `Fetcher().Identity()` matches Profile/Org/Hosts. (b) Eleven package-level seams (`newV{1,2}ClientFor*`, e.g. `apple_mdm_payloads_authoring.go:122`) call `api.NewV{1,2}Client` and read global viper at execute time, not the session fetcher. Tokens are bound to the session pointer and refuse cross-profile consumption (`TestR2CrossProfile`). Page and legacy cache keys cannot cross identities (`TestR2IdentityIsolation`). Today it is consistent; it only holds while the profile never changes. | T-6.1: route every writer client through the session |
| F7 | Med (unverified) | `AdaptiveColor` first resolves lazily inside the running Bubble Tea program, and `configureTUIAppearance` does not prime `lipgloss.HasDarkBackground()` before `NewProgram`. This is a known stall and stdin-race hazard. There is no PTY here, so I could not verify it. | T-3.1 (`cmd/tui.go`) |
| F8 | Low-Med | **Recipe Dispose race.** The window between the cancel check (`recipe_run.go:261`) and the dispatch call (`:266`) is nanoseconds normally, but the scheduler can widen it. Stress probe: 3000 runs × 30 steps gave 5 dispatch entries after cancel closed in 78k (0 after Dispose returned), and 2 of 29k after Dispose returned with `-race` at `GOMAXPROCS=2`. N1 itself is fixed (`TestR2N1TwoStepPopDuringStep1`). A step already past the check cannot be recalled. Esc in the inter-step instant is roughly a 1e-7 event. | Accept; T-5.3 can add a context-aware dispatcher |
| F9 | Low | `StatusBar.Loading` is never set, so the header "Activity" (required by T-2.2) never shows. | T-3.1 |
| F10 | Low | The shell chrome is not ASCII in `JC_TUI_ASCII=1` or plain mode. It still emits `›` and `…` (`header.go:74,77`), and the status bar border `─`. `Loading` hard-codes `…` (`loading.go:41`). `TestR2Walk` finds 420 plain/ASCII frames with non-ASCII runes. T-2.3 acceptance says plain has no box art. | T-3.1 (statusbar), T-3.x (components) |
| F11 | Low | **Weak tests.** `TestDashboardHarnessFit` only `t.Logf`s overflow (`dashboard_fit_test.go:48`), and dashboard 80x24 is still 81 columns wide. `TestAdaptiveProfiles` checks only that an escape appears or not, not that light and dark differ. `TestResizeChromeNetOncePerChange` computes `want` from the same helpers it checks. | T-5.4, T-3.1 |
| F12 | Low | **Write hints and `writable()` disagree** (`t26_session.go:15`). Screens use `Role()==""`, but `Session.Writable()` also requires a non-empty profile. With an empty profile, hints show but writes fail closed. This is rare, because the profile defaults to "default". | T-3.1 |
| F13 | Low | The unnecessary `Authorize`/`Consume` at recipe `start()` and `ExecuteReviewed(reviewed)` are redundant layers: removing either survives the suite. That is fine as defence in depth, but not covered. | T-5.3 |
| F14 | Low | **Under-filled bodies and double titles.** `list-users` at 80x24 uses 19 of 24 lines, so about 5 rows are lost. Breadcrumb and body titles duplicate ("Home › Users" over "Users (60 items)"). `d` on the Associations tab still arms an object delete. Typed-name confirmation makes it safe. | T-4.2, T-4.3 |
| F15 | Low | `App.View` does not clamp an overflowing body. On unmigrated screens that overflow, the new header (profile, READ-ONLY marker) scrolls off before the title does. | T-3.1 (shell clamp) |
| F16 | Info | R1 items N1–N4, N6, N9–N12 are fixed and tested. N5 (picker mutation from a Cmd) stays with T-4/5.3. N8 (epoch unification) stays with T-6.1. | n/a |

## Writer safety (`go test` matrix: 22 sinks × 9 scenarios, plus my probes)

Method: I ran each writer's no-session, read-only, plan-only, cancel, edit-after-plan, confirm-without-plan, arbitrary-keys, replay and confirmed scenarios, with one positive control each. I also called every internal write cmd directly with no token (`TestR2DirectCmdNoAuthorization`: 0 writes for all eight). I mutation-tested the guards: 20 mutations, 14 killed by the matrix. Two of the six that survived are also killed by other tests (policy removal in `guardDispatcher` and inner cancel removal in `guardDispatcher`). Three survivors are redundant layers: the early dispose check, `ExecuteReviewed(reviewed)` and the `Consume` in recipe `start()`. The sixth, removing the typed-name check in `executeDelete`, is covered by the typed-name gate in `Update`.

| Writer | Guarded? | Probe result | Notes |
|---|---|---|---|
| Generic form create/update, V1 and V2 (`form.go`) | Yes | 0 writes except the confirmed positive control | Plan, then `y`. The digest of the rebuilt action must equal the reviewed one. A foreign token wrote 0. B1 makes most resources unwritable. F1 redaction gaps. |
| Detail delete, V1 and V2 (`detail.go`) | Yes | Same | Typed name for users and devices. Bound to the reviewed ID; re-pointing the screen is refused. Prompt visible on both tabs at 80x24 and 100x30. |
| Fetch Create/Update/Delete, V1 and V2 (`mutation.go`) | Yes | Same | One non-nil guard required; consumed inside the Cmd. |
| Bundle apply (`bundle_apply.go`, `ExecuteReviewed`) | Yes | Same | Canonical digest; a changed plan is refused with 0 POSTs. The CLI request sequence is identical (see below). Preview shows steps and digest only. |
| Device settings, sign-in and password-sync | Yes | Same | One authorization per PUT; partial write is possible if a later one is refused. |
| Password policy (`org update`) | Yes | Same | Sends the authorized bytes. |
| Workflow authoring | Yes | Same | Always confirms now. |
| Recipe run | Yes (B2, F4) | Same | Plan match, `RecipeStepPolicy`, Dispose guard; F8 residual. A flag before the command is denied; `--org`/`--profile`/`--api-key`/`--region`/host flags are denied. |
| Apple form, Apple authoring, Windows OMA, Windows registry | Yes | Same | `authorizeMDM` plus token plus `Check` before the write. F2 blind preview. |
| Local-only: bookmarks, dashboard config, export, recipe save, `$EDITOR` | Local | n/a | Not tenant writes. |

- **Raw clients:** I grepped `internal/tui` for every write method and raw `client.*` call, and found no write outside the sinks above. No screen embeds another screen. The only production `NewApp` is `internal/cmd/tui.go:31`, which passes the session.
- **Bundle CLI semantics:** I ran `jc bundle apply`'s `BuildApplyPlan` and `Execute` on `example-baseline`, `windows-stig-cat1` and `macos-cis-lvl1` against a recording server, in `tui-wave1` and in HEAD. After normalizing the per-run Apple UUIDs, the request sequences are identical (25, 29 and 65 lines).

## Size spy, profile mismatch, cache invalidation and old constructors

- **Size and footer:** Chrome is one header line plus a 2-row footer, so the body is H−3. Screens get it once per change (push, replace, pop, resize). The status bar was always 2 rows across a width 1–220 fuzz of hints, flashes and confirm. No footer wrapped in any of the 1050 frames (`TestR2Walk`).
- **Org lookup failure:** The header shows the org ID, else "unknown", never an empty string (`TestR2OrgLookupFallback`). ANSI and newlines in names are stripped.
- **Old constructors:** All screens reach the shell through `App.mount`, which attaches the session before `Mount`, size and `Init`. No path creates a screen outside `App`. `TestUXConstructorInventory` has no missing constructors.

## Hints, keys and read-only

- I pressed every footer-advertised key on each state, in both read-write and read-only sessions at 80x24 and 200x50, then ran about 75 keys, each also followed by `y`, `enter` and `y,enter,y`, on every state in a 100x30 session. That produced 0 non-read writes.
- New phantom: `enter:check name` on an empty typed-delete prompt (benign).
- Everything else matches the baseline (listed under "Baseline exceptions" below).
- Under `read_only`, the header shows READ-ONLY on every state at 200x50. No write hint is advertised, except local recipe `n:new`/`e:edit`, which is fine. A blocked attempt flashes the profile name.

## Witness changes (`-ux-check`, 64 screen files and 2 app files differ)

- **Intended improvements:**
  - Header added on every state: `jc  profile  org  region  [READ-ONLY]  breadcrumbs`.
  - Breadcrumb moved out of the footer, so footers are hint-only and never wrap. The `FOOTER-WRAP` flag is gone from all 21 states that had it.
  - `OVERFLOW-H` is gone from 17 states: detail ×9 (including delete and export), dashboard ×2, event-detail, recipe-run-plan, apple-payloads-list, list-users-filter and mfa-overview.
  - `?:help` is omitted in text-entry states; `?` is literal there.
  - New typed-delete and export prompts show their own hints.
  - **No new overflow or footer-wrap flag in any state:** I compared 0 new flags against the baseline in `INDEX.txt` in the nocolor, read-write mode. Color, ASCII, plain and read-only gave the same flags as nocolor.
- **Neutral:** One to three fewer list rows, because the header takes a line. Hints `r:refresh` and `a:all fields` drop first at 80 columns. They still work.
- **Regressions:** None new. The two `app-*` witnesses differ because of the header.
- **Caveat on the committed harness:** The shipped fixture mounts `NewApp(root)` with no session. `-ux-check` therefore renders with write hints and write handlers off, as if read-only. I used a patched copy with a writable session; see "Interfaces to freeze".

## Baseline exceptions that remain

- Overflow: `apple-payload-form` and `form-user-edit` 80x24 (H and W); `form-user-create`, `help-from-*` (71 lines) and `patch-policies-list` (H). `mfa-overview` overflows at 200x50 (H) and, at 80x24, in width and height.
- Width: `dashboard` is 81 columns at 80x24. `apple-policies-list`, `apple-payloads-list(-filter)`, `windows-*list`, `windows-csp-list(-filter)`, `windows-oma-uri-form`, `windows-registry-form`, `device-settings`, `password-policy`, `recipe-param-form`, `detail-user-assoc(-apps)`, `detail-user-error`, `list-users-allfields`, `list-users-error`, `list-users-filter` and `home-filter` overflow in width at 80x24.
- Phantom hints: `c`/`e`/`a` on list 404, empty and error states; `s`/`c`/`e`/`a` on nested AD rules; `e`/`a` on `detail-user-error`; `a` on assoc tabs; `space` on password-policy and device-settings; the hard-coded `q:quit d:dashboard b:bookmark` root hints while typing in the Home filter.

## Interfaces to freeze for Wave 3

| Interface | Fit | Must change first |
|---|---|---|
| **Content-size semantics** (net `WindowSizeMsg`, `BodyBounds`, `ModalBounds`) | Freeze | Add an App-level body clamp (F15). Keep sending size only on change; chrome height is constant today. |
| **Session attachment** (`AttachSession` in `mount`, `Consumer`) | Freeze the mechanism | Fix B1. Make `session.New` validate fetcher identity vs profile/org/hosts (F6a). Use `Session.Writable()` for hints (F12). W6 must pin the clients (F6b). |
| **Plan/authorization** (`NewAction`, `Authorize`/`Consume`) | Freeze | Fix F1 by redacting by schema; define how array plans show fields (F2). B2. |
| **Page/cache results** (`PageResult`, `PageKey`, `PageRequest`, `LoadPage`, typed `FetchError`, `PageTraversal`, `CollectBounded`) | Freeze | None for the page path. T-4.2/4.3/5.4 must adopt it or guard the legacy `Cache.Set` (F5). Reject a zero-identity fetcher in production. |
| **State rendering** (`Empty`, `Loading`, `ErrorPanel`) | Freeze | Use the glyph set for the ellipsis (F10). I fuzzed widths 1–120 and heights 1–30 with long and CJK errors: no overflow, no credential leak. |
| **Harness** (`uxfixture_test.go`) | Keep | Give `newUXDriver` a session option. Move the committed witnesses to the new baseline once Wave 3 starts. |

## Gate results (all at c3ac1da)

| Command | Result |
|---|---|
| `go build ./... && go test -count=1 ./internal/tui/...` | PASS |
| `NO_COLOR=1 go test -count=1 ./internal/tui/...` | PASS |
| `JC_TUI_ASCII=1 go test -count=1 ./internal/tui/...` | PASS |
| `go test -race -count=1 ./internal/api/... ./internal/tui/...` | PASS (screen 66 s) |
| `go test -count=1 ./...` | PASS (55 packages ok, none FAIL) |
| `git diff --check tui-wave1..HEAD` | clean |
| `gofmt -l internal` | clean |
| `go vet ./internal/...` | clean |
| `go test -count=3 -run 'UX\|ux' ./internal/tui/...` | PASS, no flakes |
| `-ux-check` | Fails by design on 64 screen and 2 app witnesses. All classified above. |

**Not checked:** a real terminal and PTY (F7, key decoding, the OSC background query). The plain/no-border behaviour of `tui.plain` beyond glyphs and the dashboard. The Windows and Apple edit-rehydration constructors, which the harness lists as not captured.

---

# R2 recheck at c0f2cbd

## Verdict: PASS

No new blockers. Probes ran in /tmp/r2b and gates in a clean copy at /tmp/r2gate. The worktree is untouched. HEAD is c0f2cbd.

## B1: RESOLVED
- **Registry × verb probe.** The probe is `TestR2AllowlistVsRegistry` in `internal/cmd/tui_paths_test.go`.
  - 77 write verbs split into 75 authorizable and 2 hidden.
  - The hidden two are alerts/update and service-accounts/update, whose paths are unclassified. Their hints are hidden.
  - The earlier mismatch was 65 of 77 denied with hints still shown.
- **Pressed keys against a fake HTTP server** (`httptest`, counting non-GET requests), driving list, detail and form screens with a writable session:
  - All 75 shown n/E/d verbs produced exactly one guarded write at the expected method and endpoint. This covers apps, admins, commands, user-groups (`POST /usergroups`), device-groups (`/systemgroups`), ldap, radius and roles.
  - apps/update is the one case where my probe wrote nothing. My filler typed into the immutable `name` field and hit `ErrNameImmutable`. When I edited only `displayLabel`, it issued `PUT /applications/`.
  - Under read_only, no hint is shown and no write happens.
  - A forced form (`NewFormScreen` with ctrl+s then y, twice) and a forced detail delete under read_only issued 0 writes.
  - Hidden verbs with a forced form or delete on a writable session issued 0 writes.
- **Allowlist removal.** Every `session.NewAction(` call site builds argv from code:
  - Literals: password_policy, device_settings, apple/windows MDM, workflows, bundle apply and recipe run.
  - `WritePath`: detail and form, where the path is built from the registry key and a fixed verb enum.
  - No user input reaches argv, and there are no direct `session.Action{}` constructions.
- **WritePath vs the real CLI command.** Every delete path is classified destructive and every create/update path is mutating, so none is more permissive than the CLI. The three overrides land on real commands, `jc groups user|device` and `jc alerts rules`. An unclassified path fails closed. Endpoints also line up, for example `jc user-states` uses `/bulk/userstates`.

## B2: RESOLVED
- **Built-in recipes.** With a fake dispatcher and the real command classification, every built-in recipe dispatched all planned steps for a writable profile.
  - onboard-user ran 3 of 3: create, `groups add-member Eng --user usr123`, then get.
  - offboarding-audit ran 4 of 4 under both a writable and a read_only profile.
  - Under read_only, the all-read recipes ran fully: audit-*, compliance-report, mfa-enforcement-check, security-audit and password-expiry-report.
  - Under read_only, the recipes that include a write were refused upfront with 0 dispatches, naming the step: bulk-create-users, group-sync, offboard-user and onboard-user.
  - Upfront refusals (`buildRecipeSpecs` and `checkRecipePolicy` in `Init`) leave zero dispatches.
- **Adversarial captures** (probe `r2h_test.go`):
  - Captured values that cannot be confined to one argument stop the later step after the capture step has run: whitespace, `\t`, a lone `'` or `"`, NUL, C1 controls, `<no value>`, a leading `-` and `{{ .id }}`.
  - A quoted-split value (`x" --org evil "y`) collapses into one positional argument and never becomes a flag.
  - `$(id)`, `;` and backticks stay literal, since args are an array.
  - Path-change and capture-in-flag-name cases are refused upfront; the existing tests also cover them.
- **Recipe edits after confirm.** Editing, swapping or dropping steps, and editing params, stopped every changed step. Nothing outside the confirmed plan was dispatched.
  - Editing step 2 after confirm lets step 1 run, then refuses step 2. A step appended after confirm is refused.
  - Nothing in the TUI mutates a recipe.
- **F4.** Read_only runs only recipes whose steps are all read-only. Any write step is refused upfront. `RecipeStepPolicy` also re-checks each step at dispatch, using `Writable()`.

## New non-blocking findings
1. **Half-run on unusable capture (Wave 3, recipe hardening).** A capture the matcher rejects after the capture step has run leaves it partially done. Built-in captures are single-line IDs, so this is theoretical. Fix: warn in the plan that a capturing step precedes a write, or add a post-capture validity check.
2. **Capture sanitizer gap (Wave 3).** `match` rejects `unicode.IsControl` characters only, so U+202E, U+2028 and U+200B pass into the slot. The effect is one argument, with no injection. Fix: also reject Cf, Zl and Zp.
3. **Plan redaction is keyword-based (Wave 3).** `--pw`, `-p`, `--passwd`, `--bearer` and positional `password=…` values appear in plain text in `planText`. The text is shown only to the local operator. Fix: widen the keyword list.
4. **apps edit form (Wave 3, forms).** It offers the immutable `name` field, and the error only appears after confirm. Fix: drop `name` from the edit form.
5. **`scanTemplate` (nit).** It does not walk `*parse.PipeNode`, so `(.cap)` is uncounted. It is still safe because the render and match check catches it. Fix: add the case for clarity.

## Gates (all in /tmp/r2gate)
| Gate | Result |
|---|---|
| `go build ./...` | OK |
| `go test -count=1 ./...` | all ok |
| `go test -race -count=1 ./internal/api/... ./internal/tui/...` | ok |
| `NO_COLOR=1 go test -count=1 ./internal/tui/...` | ok |
| `JC_TUI_ASCII=1 go test -count=1 ./internal/tui/...` | ok |
| `go vet ./internal/...` | clean |
| `gofmt -l internal` | empty |
| `TestWriteGuardMatrix` | 199 PASS, 0 SKIP, 0 FAIL |

I did not exercise the live JumpCloud API, and I did not re-run the dispose-race stress test from the first review.
