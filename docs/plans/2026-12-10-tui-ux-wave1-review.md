## R1 review: Wave 1 (T-1.1, T-1.2, T-1.3) at 4b3d721

I reviewed `git diff 8e5d297..4b3d721` in the worktree. I did not edit or commit anything there. My throwaway probes ran in a copy at `/tmp/r1work`.

**Verdict: PASS.** There are no Wave 1 blockers, but three findings must be absorbed by named Wave 2 tasks (N1, N2, S1 below).

## Blockers
None. Frame routing is sound. The named T-1.1 cases pass: List→Help→delayed→back, two identical screens, replace or pop before the result, batch flash+refresh+pop in either order, and a covered editor deferred until reveal. The session boundary fails closed. Wave 1 changes no render output outside its own files, since `-ux-check` finds no witness diffs other than the app-flow files and a timestamp fix.

## Non-blocking findings

Ordered by severity.

| # | Sev | Where | Finding and repro | Owner |
|---|---|---|---|---|
| N1 | High (pre-existing, not a regression) | `internal/tui/screen/recipe_run.go:109` (Dispose), `:150` (goroutine) | Dispose closes the pipes, but `recipe.Execute` ignores progress-write errors (`internal/recipe/recipe.go:287`) and has no cancellation. **Repro:** I ran a two-step recipe, popped the screen during step 1, then released step 1. The dispatcher still ran step 2 (`jc users delete bob --force`). The removed comment ("exits cleanly when it writes to the closed pipe") was false. The T-1.1 brief says "no orphaned goroutine", and a user pressing Esc expects the recipe to stop. | T-2.1 (it owns `recipe_run.go` and "denial immediately before execution"). Wrap the dispatcher so it returns an error once Dispose has run. Add a spy test that counts zero dispatches after Dispose. |
| N2 | Medium | `internal/tui/app.go:95-122` (group handling) | A `tea.Batch` containing Pop, Push or Replace applies the transition only after every sibling returns, so one slow sibling delays the pop. **Repro** (`TestR1_GroupPopWaitsForSlowSibling`, probe test, not committed): `Batch(pop, slow)` leaves depth 2 until `slow` finishes. No in-tree screen combines a pop with a slow command today, only quick flash and refresh. The cause is that Flash and Refresh from an unmounted origin are dropped (`a.index(origin) < 0`). Accepting those two app-level messages from unmounted origins would let transitions apply immediately. A related edge: an empty nested `BatchMsg` returns before the `remaining == 0` check. | T-2.2 (owns `app.go`) |
| N3 | Medium | `internal/tui/app.go:183-189` | Pending messages replayed on reveal go out as concurrent `tea.Batch` closures, so their order is undefined. **Repro:** in the probe test, a covered frame's queued `[Push X, Pop]` replayed as pop-before-push in 193 of 200 runs. Replay inline in order, or use `tea.Sequence`. | T-2.2 |
| N4 | Low | `internal/tui/app.go:134` | A user-intent push or flash that arrives after its frame is covered is queued and replayed after back. **Repro:** two fast Enter presses on Home show X, then Y appears after Esc. Intent-driven transitions should be dropped, not deferred, when the frame was not covered at the time the key was pressed. | T-2.2 |
| N5 | Low-Medium | `internal/tui/screen/workflow_authoring.go:570,592` | The picker callbacks still mutate the parent screen from a Cmd goroutine (`s.rows[idx].Value`, `s.roleID`). The editor path was fixed, these were not. | Wave 4 PickList (T-4.x) |
| N6 | Medium | `internal/tui/session/session.go:55-60` | The brief calls for a redacted preview, but `Action.Preview` is a caller-supplied raw string. Nothing redacts it or ties it to `Plan`. | T-2.1: add an action constructor that derives the preview from the redacted plan. |
| N7 | Low | `internal/tui/session/session.go:31-33` (`Options`) | The session has no credential-source field. | |
| N8 | Medium | `internal/cmd/tui_session.go:15` | The session and the routing layer use two separate epoch counters (`tuiSessionEpoch` and `nextEpoch`). `App.epoch` is fixed at `NewApp`. | T-6.x must unify them and add a way to bump the App epoch on a session switch. |
| N9 | Low-Medium | `internal/cmd/tui_session.go:15` | A session with an empty profile (for example `JC_API_KEY` with no profile) makes `Check` deny every write. | T-2.1/T-2.2: make the decision explicit, since this is fail-closed. |
| N10 | Low | `internal/tui/app.go:155` | The help toggle matches `Title() == "Help"`, so any other screen titled "Help" is treated as the overlay. | T-2.2 |
| N11 | Low | `internal/tui/app.go` | `scopes` is a slice parallel to `nav.screens`. `app_test.go:229,249,253` call `app.nav.Push` directly, which breaks the invariant. Merge scopes into `NavStack`. | T-2.2 |
| N12 | Low | `internal/tui/routing.go:22` (`ScopedEngineMsg`) | A raw `tea.ExecProcess` or `tea.Exec` in a screen would deliver its result unscoped, to whichever screen is on top. Add a grep-test ban outside the scoped route. | T-2.x |
| N13 | Low | `internal/tui/screen/dashboard.go` | T-1.1 edited `dashboard.go`, which is not in its owned-file list. It is needed for the cover pause, so the ownership list should be amended. | Opus (process) |
| T1 | Low | tests | Several acceptance items are tested only nominally or not at all. The editor and recipe tests only assert that a `ScopedEngineMsg` is produced. | See below. |

Test gaps (T1):
- **Covered editor launch and recipe completion** have no App-level test. My probes show both behave correctly, including under `-race`: a covered editor launch is deferred and runs once on reveal, and `recipeDone` is routed to the covered recipe frame. T-2.x should keep versions of those probes as tests.
- **Class lookup:** `TestTUISessionSnapshot` never exercises `Lookup`.
- **Allowlist:** nothing asserts that every allowlisted path exists in `commandClass`. I checked by hand that all 14 do (13 session paths plus `jc tui`), and they have the expected classes.
- **`jc multi`:** no test covers `jc tui`. I confirmed `classifyInner(["tui"])` returns destructive, so `jc multi -- tui` now needs `--allow-destructive` and skips `read_only` profiles, as documented in `docs/AUTH.md`.
- **Cross-profile:** the "cross-session" test uses the same profile name. The check relies on session pointer identity, which works, but a test with a different profile would be clearer.
- **Recipe dispatcher:** `newTUIRecipeDispatcher()` is an unchanged wrapper (`recipe.NewDispatcher(newRootCmdForRecipeStep)`). It has no session or class gate, and it takes no session argument. Recipe steps may carry `--org`, `--api-key` or `--region`, and `config.OverrideActiveProfile` is a global side effect.

Other checks:
- **Class injection:** `Action` has no class field, and the class comes from the injected `Lookup`. A missing lookup, an unknown path, or an unrecognised class value (such as `internal`) is denied.
- **Mutable `ReadOnly` global:** there is none.
- **Dependency direction:** `go list -deps ./internal/tui/...` shows no `internal/cmd`, and `session` does not import `tui`.
- **Token replay and mismatch:** single-use tokens burn on replay or mismatch. Plan, target and session changes are all denied.
- **Role gate:** `Role != ""` denies writes, which is stricter than the single `read_only` role that exists today.

## Baseline exceptions per screen (pre-migration, from `ux-before/INDEX.txt` and the hint probes)

**New Wave 1 render regressions: none.**
- **Evidence:** the `ux-before` witnesses were generated on pre-T-1.1 code, and after T-1.1 only `app-*` and `list-devices` (a timestamp normalisation) changed. Every other state is byte-identical at 80x24, 100x30 and 200x50 in ASCII, plus the TrueColor samples.
- **Method:** I did not render a separate normal-colour walk. The witnesses cover ASCII and selected TrueColor samples. `App.View` and `helpText` are untouched by Wave 1, and `NO_COLOR=1 go test ./internal/tui/...` passes.

**No write on preview or cancel.** I drove the detail Delete prompt at 80x24 and 200x50 with each of `esc`, `n`, `q` and `x`, and none produced a write.
- List keys `n`, `e`, `c`, `a`, `s`, `/`, `?` with `esc` also produced none.
- A positive control (`d`, `y`) does record `DELETE /api/systemusers/…`, so the check can detect a write.
- The existing hint probe records no non-GET requests except the Insights count POST, which is a read.

**Footer hints vs keys that work (phantom hints, UX-30):**

| Screen | Phantom keys |
|---|---|
| `list-users-404`, `list-users-empty`, `list-users-error` | `c`, `e`, `a` |
| `list-nested-ad-rules` | `s`, `c`, `e`, `a` |
| `detail-user-error` | `e`, `a` |
| `detail-user-assoc`, `detail-user-assoc-apps` | `a` |
| `password-policy`, `device-settings` | `space` |

**Overflow and footer defects:**

| Screen | Defect | Sizes |
|---|---|---|
| `detail-user`, `detail-from-list`, `detail-user-allfields`, `detail-user-long`, `event-detail` | OVERFLOW-H (title dropped) | 200x50; `event-detail` also 80x24 |
| `dashboard` | OVERFLOW-H; OVERFLOW-W at 80x24 | 200x50 |
| `dashboard-loading` | OVERFLOW-H | 80x24 and 200x50 |
| `help-from-home`, `help-from-list` (72 lines, unscrollable) | OVERFLOW-H | both |
| `recipe-run-plan` | OVERFLOW-H | both |
| `mfa-overview` | OVERFLOW-H at 200x50; OVERFLOW-W at 80x24 | |
| `apple-payloads-list` | OVERFLOW-H at 200x50; OVERFLOW-W at 80x24 | |
| `patch-policies-list` | OVERFLOW-H | 80x24 |
| `form-user-create` | OVERFLOW-H | 80x24 |
| `form-user-edit`, `apple-payload-form` | OVERFLOW-W | 80x24 |
| `detail-user-delete`, `detail-user-export` | The prompt is glued to the full-width viewport line (OVERFLOW-W at 200x50, UX-02) | |
| `home-filter` | OVERFLOW-W | both |
| `list-users-filter` | OVERFLOW-W | 200x50 |
| `apple-policies-list`, `apple-payloads-list-filter`, `windows-policies-list`, `windows-csp-list`, `windows-csp-list-filter`, `windows-oma-uri-form`, `windows-registry-form` | OVERFLOW-W | 80x24 |
| `device-settings`, `recipe-param-form`, `password-policy` | OVERFLOW-W / FOOTER-WRAP | 80x24 |
| list and detail screens: `list-users*`, `list-devices`, `list-nested-ad-rules`, `detail-user*`, `detail-from-list` (about 21 states) | FOOTER-WRAP | 80x24 |

**Other legacy defects:**
- **Table selection:** the generic table shows no selection marker without colour (UX-06).
- **404 handling:** `list-users-404` renders as an empty list rather than an error.
- **Column alignment:** CJK and emoji names misalign columns (byte vs cell width).

## Harness robustness
- **Stability:** I ran the UX tests with `-count=5`, with and without `-race`, plus a stress run: 18 busy loops at `GOMAXPROCS=2` (`-count=2`) and 40 busy loops at `GOMAXPROCS=1`. All were green and deterministic.
- **Fragility:** the `reflect`/`unsafe` unwrap of `routedMsg` and `groupMsg` is safe because it works on a copy. It is fragile in three ways:
  - It matches the type names `tui.routedMsg` and `tui.groupMsg`.
  - It is duplicated in `uxbaseline_test.go` and `uxfixture_test.go`.
  - The timer classifier matches stack substrings (`bubbletea.Tick.`, `bubbletea.Every.`, `/cursor.`). That is tied to the pinned bubbletea v1.3.10, and the 1.5 s abandon deadline is a time dependency.
- **Recommendation:** yes, export a small test-visible seam from `internal/tui`. For example, `UnwrapMsg(tea.Msg) (inner tea.Msg, scope FrameScope, wrapped bool)` plus a `ReleaseGroupMember` helper. The screen tests cannot reach an `export_test.go`, so it has to be a non-test export. The `internal/` path keeps it non-public. The owner should be the Wave 2 task that owns `routing.go` (T-2.2, with `app.go`). Until then the harness degrades to "unrecognised message" on a rename.
- **Gate scope:** the default `TestUXBaseline` run checks determinism and file existence only. Only `-ux-check` compares against the witnesses, and it will fail on purpose once screens are migrated.

## Interfaces to freeze for Wave 2

| Interface | Fit to freeze? | Must change first |
|---|---|---|
| Frame lifetime: `FrameScope`, `Wrap`, `ScopedEngineMsg`, `FrameLifecycle` (Mount/Cover/Reveal/Dispose) | Yes. It is shaped correctly, and the fixes in N2-N4 and N11 don't alter the public surface. | Note that `routing.go` uses a distinct epoch from the session (N8). |
| Session consumer: `session.Consumer` / `tui.AttachSession` | Yes, with one condition. | Nothing calls `AttachSession` yet. T-2.2 must call it inside `App.mount`, before `Mount`, size and `Init`. Pushed, replaced, picker and directly jumped screens all pass through that point, so this is the only attach site. |
| Plan identity: `Action` {Argv, Targets, Plan, Preview}, `Authorize`/`Consume` | Mostly. The digest and single-use semantics are sound. | Add a redacting constructor (N6). `Argv` carries the path only, so executors must run exactly `Plan`. `Consume` could return a frozen copy of the action to close a time-of-check/time-of-use gap. |
| Typed destination: `session.Destination` | Yes as a data shape. | Doc-comment the intent: `ID` set means detail, otherwise list, and `Query`/`Sort`/`InsightsScope` apply to the list. Add `Validate`. |
| Dispatcher factory: `newTUIRecipeDispatcher()` | No. | It is a placeholder. Before W5 it must take the session, classify each step through `Lookup`, deny unknown or write steps, and reject or lock `--org`, `--api-key` and `--region` overrides. It must also stop after Dispose (N1). `screen.RecipeDispatcher` remains a mutable package global. |

## Gate command results (all from the worktree at 4b3d721)

All eight listed gates pass:

| Command | Result |
|---|---|
| `go build ./... && go test -count=1 ./internal/tui/...` | PASS |
| `NO_COLOR=1 go test -count=1 ./internal/tui/...` | PASS |
| `go test -race -count=1 ./internal/tui/...` | PASS (screen 51.7 s) |
| `go test -count=1 ./internal/tui ./internal/tui/screen -run UX -args -ux-check` | PASS |
| `go test -count=1 ./internal/cmd -run 'Class\|TUI\|Multi'` | PASS (including both classification lints) |
| `git diff --check 8e5d297..HEAD` | clean |
| `gofmt -l internal` | no output |
| `go vet ./internal/...` | no output |

I also ran `go test ./...` once: every package passes. Beyond the listed gates, `-count=5` on the UX tests passed, with and without `-race`.

The nine routing and session probes under `/tmp/r1work` ran green (they log findings rather than assert them). `git status` shows nothing uncommitted in the worktree.

The Wave 2 conditions for T-2.1 and T-2.2 are N1, N2, N3 and N6. Treat N1 as High.