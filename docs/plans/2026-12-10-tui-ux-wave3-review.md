# R3 review: Wave 3 at 2f43d2d

**Verdict: BLOCK**

The binding contract, help modal, plan/confirm components, clipboard/export and pins are largely sound. I found no write bypass and no dual dispatch. Four defects need fixing before Wave 4 builds on these interfaces. B1, B3 and B4 pre-date Wave 3 but sit in components or paths that Wave 3 owns and freezes. I made no edits or commits, and the worktree is clean (`git status` empty). Probes are in `/tmp/r3work`, logs in `/tmp/r3`. `/tmp/r3w2` is a clean `tui-wave2` copy used for witness comparison. I made no network calls.

## Blockers

**B1. High. The typed-name confirmation cannot contain a space.**
- **Where:** `internal/tui/component/confirm.go:76` and `internal/tui/screen/detail.go:299`. Both accept only `tea.KeyRunes`. A real terminal delivers space as `tea.KeySpace`.
- **Effect:** A device named `My Mac Pro` can never be deleted from the TUI. The bulk phrase `delete 3 users` that `Plan.Details` builds for `jc bulk users` can never be typed. The failure is closed (no delete happens) but the confirmation model is unusable for common names.
- **Repro:** `/tmp/r3work/internal/tui/component/r3_confirm_test.go` (`TestR3PhraseSpaceAndSpecials`) and `/tmp/r3work/internal/tui/screen/r3_probe2_test.go` (`TestR3TypedNameWithSpace`). Both send `tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}` and get 0 callbacks.
- **Fix, T-3.2 owner (`confirm.go`) and T-3.6 owner (`detail.go`):** Treat `KeySpace` as a rune in both input loops. Add a test that uses real space key events.

**B2. Medium-High. `Esc` and `q` abandon an in-flight delete silently.**
- **Where:** `internal/tui/screen/detail.go:381` (`hid(popCmd, nil, "esc")`, always enabled) and the global `q` at `internal/tui/t31_bindings.go:86` (`Enabled: a.browsing`).
- **Effect:**
  - `ctrl+o` and `H` are correctly refused while `deleting` is true, with a "Finish work…" flash.
  - `Esc` pops the detail frame and `q` quits. The DELETE still goes out. The result is then discarded: no "Deleted" flash, no list refresh, and the deleted row stays on screen.
  - `D` is also still enabled while deleting.
- **Repro:** `/tmp/r3work/internal/tui/screen/r3_probe3_test.go` (`TestR3InFlightDelete2`). After a typed name, `enter` and `y`, `esc` gives `deletes=1 flashes=[]` and `q` gives `quit=true`.
- **Fix, T-3.6 owner (frozen interface):** Route every leave path through one guard:
  - Make `esc`, the global `q` and the future palette honour `BusyScreen` and `SafeToLeaveScreen`.
  - Disable the screen's `esc` binding and `D` while `d.deleting`.
  - Alternatively, have `appPop` keep the result path alive.
- **Test gap:** A test that deletes the `H` handler's `canLeave` call still passes the whole suite (mutation M7e survived). Only `ctrl+o` is covered.

**B3. High. The Table lets terminal control sequences through from data.**
- **Where:** `internal/tui/component/table.go:262` (`cellValue`) and `truncateToWidth`. The Table never strips controls. `truncateToWidth` only truncates ANSI-aware.
- **Effect:**
  - An OSC52 sequence, ESC[2J, a C1 CSI, a bell, or a U+202E bidi override in a tenant-controlled field reaches the terminal.
  - A user's `lastname` of `x\e]52;c;QUJD\ay` writes the admin's clipboard.
  - `\r` also survives the Renderer path.
- **Pre-existing:** I confirmed the same on `tui-wave2` (`/tmp/r3w2`). But T-3.3 rewrote this file, its brief says "safe grapheme/ANSI truncation" and "ANSI in data" is in the R3 brief, and the plan makes names and payloads untrusted terminal text.
- **Repro:** `/tmp/r3work/internal/tui/component/r3_table_test.go` (`TestR3TableRawControls`). Width and height never overflowed, but raw ESC and BEL survive in the output.
- **Fix, T-3.3 owner:** Strip C0, C1 and ESC sequences and Cf/bidi controls in `cellValue` and in header titles, before width is computed. Add a test that asserts the output contains no `\x1b`.

**B4. High. `persistable()` does not stop flag-bound or env-bound values reaching disk on a pin or bookmark save.**
- **Where:** `internal/config/config.go:657`. The Wave 3 fix covers only the top-level `api_key` and `JC_ASK_API_KEY`.
- **Repro (config only):** `/tmp/r3work/internal/cmd/r3_cfg_test.go`. Run a command with `--force --plan --verbose --no-cache --org zzz` so the pflags are bound, then call `config.SetTUIBookmarks([...])`. The written config contains:
  - `force: true`
  - `plan: true`
  - `verbose: true`
  - `no-cache: true`
  - `org: zzz`
  - about 20 default keys (`all`, `brief`, `ids`, `query` and others)
- **Env leak:** `JC_OUTPUT=yaml` becomes `defaults.output: yaml`. The env `JC_API_KEY`, `JC_ASK_API_KEY` and `JC_REGION` did not leak.
- **Real path:** `jc tui --org prod`, then `b`, persists a top-level `org: prod`. A persisted `force: true` or `plan: true` silently changes later CLI commands. Wave 4's `b` (save pin) will make this the common path.
- **Auth path is fine:** The profile `api_key` written by `SetProfileField` still persists.
- **Related, from code reading, not probed:** `persistable()` serialises the in-memory viper, so a pin save overwrites any config edit another process made after `config.Init()`.
- **Fix, T-3.5 owner:** Take `92b7706` from `fix/config-write-leaks-impl`. It writes the on-disk document plus an explicit `persisted` key set via `PersistSet`, and drops the stale flag-mirror keys. `SetTUIBookmarks`, `writePins` and `SetProfileField` must route through `PersistSet`, then re-run the `TestConfigSet_DoesNotPersistEnvOrFlags` equivalent against pins. It also touches `dashboard_config.go`, which is outside T-3.5, so serialise that handoff.

## Non-blocking findings

| # | Sev | Finding | Task |
|---|---|---|---|
| N1 | Med | **Redaction still leaks, by default.** The sensitive-paths mechanism is good and fit to freeze, but the built-in heuristics leak these when a screen does not pass paths. Probe: `/tmp/r3work/internal/tui/session/r3_redact_test.go`.<br>- **Query and fragment secrets:** `sig`, `Signature`, `X-Amz-Signature`, `code`, `sas`, `#access_token=`.<br>- **Path tokens:** Slack-style webhook paths unless the key says "webhook".<br>- **Windows MDM rows:** OMA `oma_uri` and `omaUri` rows, `uri` values containing "Pass" or "Cred", and registry `data` / `customData` rows.<br>- **Blobs:** `p12`, `pfx`, `payloadContent`.<br>- **Free text:** `Bearer x` and `token=x` strings, and `script` / `launchString`.<br>- **Argv leaks:** `--pass`, `--cookie`, `--session`, `--jwt`, `--sig=`, `--header=Authorization:x`, `--data={"password":…}`, `-t x`, `--mfa-code`, `--code=`.<br>- **Redacted correctly:** `--password=x`, `-p x`, `--pw x`, `--bearer x`, URL userinfo, `?token=`, nested arrays, JSON-in-string, and `uri`/`value` pairs whose uri says PSK.<br>- **Over-redaction (safe direction):** `keyboardLayout`, `author`, `shipping`, `pinned`, `typing`, `mappingRules`, `authType` and `hashAlgorithm` all show `[redacted]`. This hides useful plan content.<br>- **Adoption rule:** No screen may adopt `NewAction` without schema-sensitive paths. Redact by schema, not by name. | T-4.4, T-5.1, T-5.2 (R2 F1, F2 carry over) |
| N2 | Med-High (usability) | **Generic form at 80x24: the focused last field and the inline key hint are now clipped.** The F15 body clamp keeps the header but cuts the bottom.<br>- **Repro:** `r3_probe9_test.go`. Open New User, `tab` 20 times: `password_confirm` and the "esc: cancel" hint line are not visible, and the footer shows only `F1:help`.<br>- **Why it is not a flagged regression:** `-ux-check` stays clean because the harness does not detect bottom clipping.<br>- **Comparison:** In Wave 2 the focused field was visible, and the header scrolled off instead. Wave 3 swapped one for the other.<br>- **Pressure:** Wave 4 is the first chance to fix it. | T-4.4 (forms must consume the net size) |
| N3 | Med | **Footers of unmigrated screens now show only shell keys** (item 8 rating below). | T-4.4, T-5.1 to T-5.3, T-5.8 |
| N4 | Med | **List has no horizontal scroll.** `h` and `l` are not bound on the list, and the list still uses the legacy `Columns`, not `Specs`. At 80x24 `list-users` now shows 5 of 6 columns (`suspended` is dropped) with no indicator. Wave 2 compressed all columns. | T-4.2 |
| N5 | Low-Med | **`SetTUIBookmarks` reorders mixed pins.** Stored `[resource:users, object, resource:devices, query]` becomes resources first, then the others (`r3_pins_test.go` `TestR3Ordering`). Unknown fields in a pin are dropped on rewrite. Legacy `tui.bookmarks` entries that fail validation are silently left out of `tui.pins`. | T-4.6 (home to `SavePins`) |
| N6 | Low-Med | **Leave-guard internals are fragile.**<br>- `canLeave` finds forms by reflect type name (`FormScreen`, `AuthoringScreen`, `EditorScreen`, `t31_bindings.go:56`).<br>- `routeKey` special-cases `DashboardScreen` by name (`:154`).<br>- No production screen implements `DirtyScreen`.<br>- `statusBar.Loading` is never set, so its check in `canLeave` is dead (the header "Activity" now comes from `BusyScreen`).<br>- A clean, unedited form blocks `ctrl+o` and `H`; the user must use `Esc`. | T-4.4 (forms implement `Dirty()`), T-5.4 |
| N7 | Low | **Dashboard.** `F2` on the dashboard pushes a second dashboard and refetches 13 requests. The dashboard's own hint line still advertises the legacy `c:config`; the new key is `,` and works. | T-5.4 |
| N8 | Low | **Detail `D` on the Associations tab** is an inert teach flash ("Remove link arrives in a later update"). It never deletes the object (checked, and mutation M4 killed). The advertised remove-link comes in T-4.3 and T-5.6. | T-4.3, T-5.6 |
| N9 | Low | **System Insights table picker** (unmigrated): typing `q` or `H` in its `/` filter quits or goes home. The picker is not a `TextInputScreen`, so `q`, `?`, `H` and `ctrl+o` all fire. `q` is pre-existing; `H` and `ctrl+o` are new globals. | T-5.8 (also fix with the picker) |
| N10 | Low | **Perf.** `Table.View` hashes every row on each call (about 10 ms for 10k rows of 1 KB). `SortRows` on 10k rows took 286 ms because it re-parses JSON per comparison. | T-4.1, T-4.2 |
| N11 | Low | **Test quality.**<br>- `TestUXT36EveryAdvertisedKeyReacts` accepts "any view change", so a key can pass for the wrong reason. It covers 20 states at 80x24 only.<br>- Mutation M7e (the `H` leave guard) survived the full suite.<br>- `clipboard_test.go` `init()` leaks about 60 `jc-screen-test-*` directories into `$TMPDIR`. | T-6.3 (binding audit), T-7.1 |
| N12 | Info | **`ctrl+o` and `F2` decoding** on real terminals is unverified (no PTY). The F7 fix exists only as a source-order test (`TestT36TerminalQueriesPrecedeProgramStart`). | T-6.2 |

## Item 1: acceptance per card

| Card | Result |
|---|---|
| **T-3.1** | Bindings, `BindingMap` help and dispatch, `InstallGlobal` and the help modal all work. Help is built from the same bindings that dispatch (mutations M1 to M5 killed). Weakly tested: the `H` leave guard (N11) and the reflect-name Dirty detection (N6). The F2 global is installed in `cmd/tui.go` and uses `BrowseMode`. |
| **T-3.2** | `Confirm`, `PlanView` and `Plan.Execute` are sound: single-use, session-bound, read_only denied, safe under concurrency. The gap is B1. Screens have not adopted it, so `detail.go` still uses its own prompt. The confirmation model is therefore not yet exercised end-to-end. |
| **T-3.3** | Column specs, grapheme-safe width and gutters hold, but B3 is open. List does not use the new Specs (N4). |
| **T-3.4** | Honest clipboard results and export checked (item 7). Nominally tested: the OSC52 write path (only non-TTY and a fake writer). |
| **T-3.5** | Scope isolation and no-partial-overwrite verified (item 6). The `persistable()` claim is only met for API keys (B4). |
| **T-3.6** | Bindings for list, detail, home and event are consistent. The key-press test is real but permissive (N11). B2 is open. |

## Items 2 and 3: key contract, collision table, help truth

**Method:** I ran 33 keys against 23 states at 80x24: 20 from `t36States()` plus 3 extras (an in-flight delete, associations, and a group detail with no typed name). That gave 736 rows in `/tmp/r3/keymatrix.txt`. I also ran dashboard, in-flight and typed-name probes.

**Collision table summary** (✓ = verified, with side effects counted from the fake network and clipboard log):

| Key | List | Detail Fields / Assoc | Event | Home | Dashboard | Typed delete | Armed confirm | Export prompt | Help open |
|---|---|---|---|---|---|---|---|---|---|
| `d` | inert ✓ | teach "Delete moved to D", never deletes ✓ | inert | opens dashboard + flash (alias) ✓ | scrolls/inert | literal | inert | cancel | swallowed |
| `D` | inert | Fields: delete prompt (RW) or write-blocked flash (RO). Assoc: inert teach, never deletes ✓ | inert | inert | inert | literal | inert | cancel | swallowed |
| `e` | teach "Export moved to ctrl+e", no export ✓ | edit (or teach if no update verb), never export ✓ | teach | inert | inert | literal | inert | cancel | swallowed |
| `E` | inert | edit + flash (alias, one action) ✓ | inert | inert | inert | literal | inert | cancel | swallowed |
| `c` | copy id + flash ✓ | copy id + flash ✓ | copy JSON + flash ✓ | inert | settings (alias) ✓ | literal | inert | cancel | swallowed |
| `y` | copy id | copy id | copy JSON | inert | inert | literal | **delete only for non-typed deletes** | cancel | swallowed |
| `Y` | copy CLI (hidden if not expressible) | copy CLI | inert | inert | inert | literal | inert | cancel | swallowed |
| `ctrl+e` | export prompt | export prompt | export prompt | inert | inert | inert | inert | n/a | swallowed |
| `ctrl+o`, `H` | back / home if safe | back / home if safe (refused while deleting) | back / home | n/a | back / home | inert | inert | inert | swallowed |
| `q` | quit | quit (but see B2) | quit | quit | quit | literal | inert | cancel | swallowed |
| `?` | help | help | help | help | help | **literal** | inert | cancel | closes help |
| `F1` | help | help | help | help | help | **opens help** | **opens help** | **opens help** | closes help |
| `F2` | dashboard | dashboard | dashboard | dashboard | pushes another dashboard (N7) | inert | inert | inert | swallowed |
| `j`, `k` | rows | scroll / rows | scroll | grid | scroll | literal | inert | cancel | scroll help |

- **Old `d` never executes.** Home alias `d` opens the dashboard with a flash; that is an intended alias, not a delete.
- **No dual dispatch.** Every "teach" flash is a separate no-op binding. Each key does one action per context; zero writes in all rows except the legitimate delete.
- **Filters:** `j`, `k`, `q`, `?` are literal in the Home and List filters. In `list filter typing` and `home filter` only `F1` changed the screen mode.
- **Typed-name delete:** I tried `qd?DyH-x` using real key events. `q`, `?`, `d`, `D`, `y`, `H` and `F2` are literal. `F1` opens help and `Esc` closes it with the draft intact (`qd?D` kept). The final enter armed the delete and `Esc` cancelled it with 0 DELETEs.
- **F1 and `?`:** `F1` opens help from every state including filter, typed confirm, armed confirm and the export prompt. In the filter, `?` stayed literal after help closed (`abcdef?`).
- **Help while loading:** F1 opened help while list rows were in flight. The rows arrived under it and were present after `Esc` (`r3_probe4_test.go` passed).
- **Read-only:** `y`, `Y`, `ctrl+e` and `D`/`e`/`E` all gave 0 writes. A walk over every registry entry's list and detail bindings (`r3_probe7_test.go`) found zero write-verb hints in a read_only session. `D`, `e` and `E` explain the block with a flash that names the profile.
- **`ctrl+o` and `H` only in browse mode:** inert in every modal state, and refused (flash) while a delete is in flight (the other leave paths are B2).
- **Advertised keys react:** `TestUXT36EveryAdvertisedKeyReacts` with `-count=5` ran 100 subtests, all PASS. See N11 for the permissiveness.
- **Help at 80x24 and 200x50** in colour, NO_COLOR, ASCII and plain: no overflow flags. A 16-row terminal gets "Up/Down: scroll". Focus and draft restore on close.
- **`ctrl+c` while armed:** still quits, as intended.

## Item 4: Table v2 cell widths

I fuzzed these inputs, each at widths 1 to 40, with and without Specs: CJK, combining marks, ZWJ emoji, flags, tabs, newlines, ANSI, OSC52, empty cells, very long text, empty tables and a cursor on the last row.
- No line exceeded the width in any case.
- The focus marker is visible in every mode: `▌` in Unicode, `>` in ASCII and plain. It is also present at widths 1 to 3.
- Controls survive in the output (B3).
- `RowAt` maps header lines to "no row" and body lines correctly.

## Item 5: confirm and plan

- **Fuzz:** 300 targets plus a 200-character CJK name at sizes from 80x24 down to 3x1, scroll offsets 0 to 1000, normal and plain. No overflow. `Target:` is always visible when width is 10 or more, and the decision line is visible when height is 2 or more.
- **Execution safety:** 50 concurrent `Execute` calls fired the callback once. A foreign session, a nil session, a read_only session and an invalidated plan all gave 0 writes. Pressing `y` three times fired once. `NewConfirm` with the wrong session gave 0 writes.
- **Redaction:** see N1. B1 is the confirmation defect.

## Item 6: pins and config

- **Scope isolation:** B cannot see A's object pins. B saving its own list keeps A's pins. A cross-scope save is rejected. `TUIBookmarks()` exposes resource keys only.
- **Clear and restart:** `SetTUIBookmarks(nil)` then restart does not resurrect the legacy bookmarks.
- **Failed migrations:** a corrupt pin entry, a wrong-typed `pins`, a read-only file, an unwritable directory and a file corrupted after `Init`. In every case there was an error, the original bytes were unchanged, no `.tmp.yaml` was left and the in-memory pins were restored. A successful write sets file mode 0600.
- **Gaps:** N5, plus B4 above, which also covers the broader-fix assessment.

## Item 7: clipboard, export and CLI equivalents

- **Copied claims:** only a native success says "Copied". An OSC52 attempt says "Sent to terminal clipboard (may be unsupported)" at Warn level. A failure says "Clipboard unavailable". Mutation M18 (claiming Copied for OSC52) was killed.
- **Payload hygiene:** no OSC52 payload appears in any witness or log. Flash text is control-stripped (`cleanText`). Payloads over 74,994 bytes are refused.
- **Export:** paths are absolute, and Downloads is used only if it is an existing directory, else the absolute cwd. The key is sanitised, so `users/../x` becomes `users____x`. The file mode is 0600. A rename failure or a read-only directory leaves no temp file. `/tmp/r3work/internal/tui/screen/r3_export_test.go` checked all of it.
- **CLI equivalents:** the cmd test `TestTUICLIEquivalentUsesRealFlags` resolves each argv against the real cobra tree and requires a `list` or `get` leaf with class read-only and real flags. `TestTUICLIEquivalentTableNeverInventsFlags` also passes. `Y` is hidden when a view is not expressible (the `cliOK` predicate). Mutation M12 (skipping the filter round-trip) was killed.

## Item 8: render walk and witness classification

**How I measured:**
- **Witnesses:** I regenerated the witnesses in a scratch copy of `tui-wave2` (`/tmp/r3w2`) and in this tree (`/tmp/r3work`), using the `-update` flag in each scratch tree. I then diffed `INDEX.txt` and the witness files. The committed repo's own `-ux-check` fails by design. 66 witness files differ (64 screen plus 2 app).
- **Walk (`TestR3Walk`):** 23 states × {80x24, 200x50} × {colour, NO_COLOR, ASCII, plain} × {writable, read_only}, plus opening and closing help in each.
- **Harness caveats:** `FOOTER-WRAP` in plain mode is an analyzer artifact. The plain footer is one 76-cell line. "NO HELP SHOWN" came from the `help open` state toggling help closed with a second F1.

**Classification relative to Wave 2:**
- **Flags:** 0 new flags. 75 old flag instances are gone: `OVERFLOW-W` on dashboard, `home-filter`, list filter, assoc tabs, `list-users-error` and `list-users-allfields`; `OVERFLOW-H` on `form-user-create`, `help-from-*`, `mfa-overview` and `patch-policies-list`; and others. The bounded help modal and the body clamp account for most of these.
- **Intended changes:**
  - Footers derive from bindings: `y:copy id`, `ctrl+e:export`, `ctrl+o:back`, `H:home`, `F1:help`.
  - The header shows "Loading..." while busy.
  - The legacy phantom hints (`c`, `e` and `a` on empty, error and 404 lists) are replaced by working `Y` and `r`.
  - The table has a focus gutter, an `n/N` position, and a `#`/`.` scroll marker.
  - Help no longer overflows (71 lines down to bounded).
  - The write-blocked flash on delete is now "Delete moved to D", because the harness keys are teach-only there.
- **Neutral:** one fewer list row in a few states (the header and gutter take a line), and `esc:back` is no longer in the footer for migrated screens (`Esc` still works but is unadvertised).
- **Regressions:** N2 (form focus and hint clipped), N4 (list drops its last column with no scroll), and N3 (below).

**New regressions on screens touched in Wave 3:** N4 on list. B2 on detail. B3 on Table-using screens.

**Unmigrated screens now show only shell keys (form, password_policy, device_settings, workflow_authoring, recipe_list, table_picker, dashboard, insights-form).**
- **Rating:** Medium for the non-text screens, High for the form family. Users will hit this before Wave 4 or 5. `recipe_list` lost `n:new e:edit /:filter r:reload` and `device_settings` / `password_policy` lost their action hints; those only return in T-5.3 and T-5.8.
- **Text-input forms are worse.** They are `TextInputScreen`s with no `BindingProvider`, so the footer is only `F1:help` and the help modal lists only the Global group. Several of these forms never advertised `ctrl+s` at all, and the generic form's inline hint is now clipped (N2).
- **Mitigation:** Pull T-4.4 forward, or have each form render its own inline hint within the net size. It is by-design per the plan's rollout rule ("unmigrated screens get only installed, app-handled globals"). It is still a user-visible regression for three waves.

## Baseline exceptions remaining

These are on untouched screens and are not new regressions:
- **Phantom or stale hints:** nested AD rules `s`, `c`, `e`, `a`; `space` on `password-policy` and `device-settings`; the dashboard `c:config` hint; the `recipe-param` inline hint.
- **Width and height overflow:** `apple-policies-list`, `windows-csp-list`, `windows-oma-uri-form`, `recipe-param-form`, `password-policy`, `device-settings` and `mfa-overview` (in these only `OVERFLOW-W/H` flags vanished through the clamp, not the underlying layout).
- **System Insights picker:** `q` and `?` fire while typing a filter (N9).
- **Unmigrated hint model:** the `?` literal where text screens have no `TextInputActive`.

## Interfaces to freeze for Wave 4

| Interface | Fit | Change first |
|---|---|---|
| **Binding and leave hooks** (`Binding`, `BindingProvider`, `BindingMap`, `InstallGlobal`, `BusyScreen`, `SafeToLeaveScreen`, `DirtyScreen`, `ConfirmingScreen`, `TextInputScreen`) | Freeze the types after B2 | One leave guard for every leave path, not just `ctrl+o` and `H`. Replace the reflect-name sniffing with a real `Dirty()` on forms. Drop the dead `statusBar.Loading`. Test the `H` handler. |
| **Confirmation model** (`Plan`, `Confirm`, `PlanView`, `NewAction` with sensitive paths, `RedactPlan`, `SanitizeArgv`) | Freeze after B1 | Handle `KeySpace`. Require adopters to pass schema-sensitive paths (N1). Do not rely on the default heuristics. |
| **Column specs** (`Column`, `SortType`, `Table.Specs`, `SortRows`, `ScrollHorizontal`, `RowAt`) | Freeze after B3 | Table sanitises control sequences. Document that `Renderer` output is untrusted. Cache hashing and sort cost are not interface issues. |
| **Pin schema** (`Pin`, `PinScope`, `LoadPins`, `SavePins`, `PinKind`) | Schema fit; storage not yet | Fix B4 so pin writes cannot carry flags or env. Preserve mixed order when saving bookmarks (N5). Decide whether unknown fields are kept on rewrite. |
| **Command display** (`CLIView`, `CLIEquivalent`, `ErrNotExpressible`, `CopyToClipboard`, `ClipboardResult`) | Freeze | None. The hand-maintained `cliTargets` is guarded by the cmd test, which must keep running in W4. |

## Gate results

All gates ran from a scratch copy (`/tmp/r3work`) of this tree, except the two that need the real tree, which I ran there.

| Gate | Result |
|---|---|
| `go build ./... && go test -count=1 ./...` | PASS, 55 packages ok |
| `NO_COLOR=1 go test -count=1 ./internal/tui/...` | PASS |
| `JC_TUI_ASCII=1 go test -count=1 ./internal/tui/...` | PASS |
| `go test -race -count=1 ./internal/api/... ./internal/tui/...` | PASS |
| `go test ./internal/config ./internal/cmd -run 'TUI\|Bookmark\|Pin'` | PASS |
| `go test -count=3 -run 'UX\|T36' ./internal/tui/...` | PASS |
| `go test -count=5 -run TestUXT36EveryAdvertisedKeyReacts ./internal/tui/screen` | PASS (100 subtests, 0 FAIL) |
| `TestWriteGuardMatrix` | 199 PASS, 0 SKIP, 0 FAIL |
| `go vet ./internal/...` | clean |
| `gofmt -l internal` | clean |
| `git diff --check tui-wave2..HEAD` | clean |
| `-ux-check` | The repo's own run was not executed. I regenerated W2 and W3 witnesses in scratch and diffed them: 66 files differ, 0 new flags (classified above). |

**Mutation checks I ran:** 18 mutations against the production code. 15 were killed. M6 and M7 survived only the narrower `-run` pattern, and M6 was killed by the full package. M10 was killed by the full suite. M13 did not apply. M7e (the `H` handler's guard) survived everything, which is the N11 test gap.

**Not checked:**
- A real terminal and PTY, including key decoding for `ctrl+o` and `F2` (N12).
- Cross-process config overwrite, which I read from the code but did not probe (B4).
- Live OSC52 delivery to a terminal.
- The `fix/config-write-leaks-impl` branch itself: I read its diff and its test but did not run it against the pin paths.

---

# R3 recheck: Wave 3 at 61eb526

**Verdict: PASS.** B1–B4 are all closed. I found no new blocker. The worktree is clean (`git status` empty), and probes are in `/tmp/r3c` (scratch copy), with no network calls.

## B1 — closed
Probes: `r3c_test.go` `TestR3CTyped`, 15 cases through the App with real `KeySpace` events, all pass.
- `My Mac Pro` typed as My, space, Mac, space, Pro gives 1 DELETE. A single rune burst containing spaces gives 1.
- Tab, arrows and backspace across spaces give 1 once the name is re-typed correctly. Mismatches give 0.
- `Mac ` (a real trailing space in the name) works.
- Nothing is written for any of these: leading space, trailing space, a doubled space, case change, NBSP, `y` without `enter`, or a mismatch followed by `y`.
- `y`/`enter` spam gives exactly 1 DELETE.
- `delete 3 users` is covered by the t37 component tests (the confirm path was not re-run through the App).
- **Whitespace decision:** keep exact match with no trimming. It fails closed and a name may legitimately contain spaces.
  - Wave 4 could add an "exact, case-sensitive" hint to the prompt.

## B2 — closed for delete
**Behaviour.** I sent 37 keys during an in-flight delete. Each ended with 1 DELETE, no quit, and a "Deleted" flash that arrived afterwards.
- esc, q, ctrl+o, H and D are refused, and `D` and `esc` also get the "Delete in progress" flash.
- Other keys (`e`, `E`, tab, enter, `y`, `r`, `h`/`l`, `?`) do nothing harmful.
- `F1` and `?` push help. The result still lands, and the screen is gone once help is closed.
- ctrl+c quits.
- Leaving works after a failed result.

**Hooks.** A hook-style global returning Pop or Replace while a screen is busy is refused (the app-level backstop).
- The home `d` alias cannot be reached, because home is not the current frame.

**Mutation check.** Removing the guard fails a test every time, except the backstop.

| Removed | Result |
|---|---|
| `refuseLeave(true)` from `q` | `TestT37LeaveRefusedDuringInFlightDelete` fails |
| `leave(false)` from ctrl+o | fails: T31 busy, T36 busy, T37 (x2) |
| `leave(true)` from H | fails: T37 (x2) |
| detail `esc` binding gate | fails (T37 leave test) |
| `app.go` intent-Pop/Replace backstop | **survives**, no test covers it |

## B3 — closed
- **Table probes.** The old R3 table probes (`TestR3TableFuzz`, `TestR3TableRawControls` and the rest) pass. Width never overflows, and no control character survives.
- **New attack matrix.** 35 inputs (OSC52 with BEL and ST, CSI, C1 CSI/OSC, DCS, APC, PM, SOS, unterminated and bare ESC, BEL, CR, NUL, DEL, bidi, U+2028/9, NEL, invalid UTF-8, SGR from data, OSC8 hyperlink) across 22 sinks, in 4 modes.
  - Sinks: Header, StatusBar, HelpModal, PlanView, ErrorPanel, Empty, Loading, StatCard, Sparkline, Progress, BarChart, Confirm and Table (including column titles and a Renderer).
  - Modes: Unicode+colour, ASCII+colour, ASCII+NO_COLOR and Unicode+NO_COLOR.
  - In plain modes there is no ESC, BEL, C1 or bidi character. In colour only SGR remains (from the styling, never from the data).
- **Hash-skip shortcut.** The per-row hash feeds only the column-width cache. `View` renders cells live from `t.Rows`, so an in-place byte edit gives stale widths, not stale data.
  - Nothing in `internal/tui` mutates row bytes in place, and no screen ever bumps `Revision`.
  - Every `Rows =` assignment installs a new slice (`sortLocally`, `copyRows` and the others copy).
  - The retained `*byte` stops the allocator reusing an old row, so a replaced row cannot alias an old one.
  - **Rating: Low and latent.**

## B4 — closed
- **Flags and env.** `TestR3FlagLeakOnBookmarkSave` and `TestR3EnvLeakOnBookmarkSave` now pass.
  - Run with `--force --plan --verbose --no-cache --org zzz --api-key`, then `SetTUIBookmarks` and `SavePins`. The file holds only `active_profile`, `profiles.default.api_key` and `tui.pins`.
  - `JC_OUTPUT`, `JC_API_KEY`, `JC_ASK_API_KEY` and `JC_REGION` do not leak.
- **Profile key.** `SetProfileField` still persists the profile `api_key`.
- **Two processes.** A loaded the config, B rewrote the file, then A saved pins, bookmarks and a profile key.
  - B's `active_profile`, new profile, `defaults.limit: 77`, `output` and `region` all survive. A's stale `limit: 10` is not written back.
  - I tested this by rewriting the file between A's `Init` and its saves, not with two real processes. There is no file locking, so a true simultaneous read-modify-write is last-writer-wins. `TestR3Concurrent` passes.
- **Only writer.** `viper.WriteConfigAs` appears only in `config.go:811`.

## N5 and pins
- **Pin order.** Mixed pin order is preserved (`TestR3Ordering`).
- **Unknown fields.** An unknown pin field (`future: keepme`) survives a rewrite.
- **Failures.** Corrupt, read-only and unwritable cases leave the file byte-identical, and the file mode stays 0600.
- **Legacy bookmarks.** The legacy `tui.bookmarks` list is never resurrected after a clear.

## New findings (non-blocking)
| # | Sev | Finding | Task |
|---|---|---|---|
| F1 | Low-Med | **`q` quits during an in-flight form create or update.** `FormScreen` is not a `BusyScreen`, so `writing()` never sees `submitting`. Probe: edit `user01`, change a field, ctrl+s, `y`, `q`. One PUT went out and the app quit with the result discarded. ctrl+o, H and esc were safe, because the form is Dirty and esc is swallowed. Fix: `Busy() = submitting`. | T-4.4 |
| F2 | Low | **`e`/`E` push an edit form over a detail whose delete is in flight.** The delete result is deferred until the form pops. Fix: gate `editOK` on `!d.deleting`. | T-4.3 |
| F3 | Low | **No test covers the `app.go` intent-Pop/Replace backstop.** `homeMsg` bypasses it and is guarded only in `leave()`. This is unreachable from outside the `tui` package today, but any in-package palette emitting `homeMsg` would skip the guard. Fix: test the backstop and guard the `homeMsg` case. | T-5.9, T-6.3 |
| F4 | Low | **PlanView, Confirm and the other composed-string sinks sanitize the whole composed string.** A raw target containing an unterminated OSC eats the trusted `| Org: ProdOrg | Count: 1` text on the same line. It is unreachable through `Plan.Details`, because `SanitizeArgv` hides odd arguments. Fix: sanitize each field, then compose. | T-4.4 |
| F5 | Low | **Detail delete prompt prints `deleteInput` unsanitized.** A pasted ESC reaches the terminal; it is self-inflicted. The Wave 4 audit already lists screen sinks like this. | T-4.3 |
| F6 | Low | **`SaveTUIBookmarks` warnings about dropped legacy entries are not shown in the TUI.** Only `jc doctor` shows them. | T-4.6 |
| F7 | Info | **Capital `Y` confirms a no-phrase plan** (pre-existing, `ToLower`). | T-4.5 |

## Divergence from 92b7706
- **Identical.** `PersistSet`, `writeConfig`, `insights.go`, `dashboard_config.go` and the core persist tests are the same on both sides.
- **Different.**
  1. `TUIBookmarks()` and `SetTUIBookmarks()` in `config.go` read and write `tui.pins` (via `tui_pins.go`). 92b7706 does `PersistSet("tui.bookmarks")`.
     - The legacy `tui.bookmarks` list is migrated on first save and then left stale, never rewritten.
     - An older `jc` binary reads the stale legacy list.
     - A newer pin edit that an older binary overwrites in `tui.bookmarks` is ignored once `tui.pins` exists.
     - Expect a merge conflict in `config.go` at those two functions.
  2. `doctor.go` appends `LegacyBookmarkWarnings()`.
  3. `persist_test.go` has a 3-line assertion change, because bookmarks now land in `tui.pins`.
  4. `config_persist_test.go` adds `TestTUISaves_DoNotPersistFlagsOrEnv`.
  5. `tui_pins.go` and its tests exist only on this branch.
- **Missing.** Nothing from 92b7706 is missing here.

## Gates
All pass, run in the worktree.
- `go build ./... && go test -count=1 ./...`: pass.
- `NO_COLOR=1` and `JC_TUI_ASCII=1` with `./internal/tui/...`: pass.
- `go test -race -count=1 ./internal/api/... ./internal/tui/...`: pass.
- `-count=3 -run 'UX|T36|T37'`: pass.
- `TestWriteGuardMatrix`: 198 subtests plus the parent, so 199 PASS lines.
- `go vet ./...`: clean.
- `gofmt -l internal`: empty.

Not checked: real-terminal decoding of KeySpace and F2 (no PTY), and truly simultaneous two-process writes.
