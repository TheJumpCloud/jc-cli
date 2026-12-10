# ux-before: baseline witnesses of the current TUI

Produced by task T-1.3 at base commit `8e5d297` (code state of `f1e0726`).
These files record what the TUI renders **today**, including its defects. They
are evidence for the overhaul, **not goldens to preserve**. A migration that
changes a witnessed screen is expected to; regenerate with `-update`.

## What is here

| File | Content |
|---|---|
| `<state>.txt` | One screen state at 80x24, 100x30 and 200x50, focus at top and bottom, ASCII colour profile (monochrome: lipgloss strips every style, as under `NO_COLOR`). Selected states add one 100x30 TrueColor render with ESC shown as `␛`. Followed by a hint probe and the recorded side effects. |
| `app-*.txt` | App-level flows through the real `tui.App` (UX-01), written by `internal/tui/uxbaseline_test.go`. |
| `INDEX.txt` | One row per state, size and focus: line count vs height, widest line vs width, footer height, auto-detected flags. |

Each section header gives `frame: lines N/H | widest N/W | footer-lines N | flags`.
The frame shown is **what Bubble Tea would put on the terminal**: only the last
H lines survive and each line is cut at W cells. `dropped-top` lists lines
scrolled off the top (usually the title); `cut-at-right` lists the text cut off
(L = line number in the raw view). Flags:

- `OVERFLOW-H`: the view has more lines than the terminal; the top is lost.
- `OVERFLOW-W`: a line is wider than the terminal; its tail is cut.
- `FOOTER-WRAP`: the status bar takes more than one row under its rule.
- Hint probe (200x50 only, so the footer is complete): every `key:action` hint
  in the footer is pressed on a fresh build. `PHANTOM` means the key changed
  nothing observable (view, side effect, quit). It is a witness, not a proof of
  correctness: `ok` only says something happened.

## Running

```bash
go test -count=2 ./internal/tui/...                       # determinism + files exist (default)
go test ./internal/tui ./internal/tui/screen -run 'TestUX' -ux-check   # strict diff vs stored
go test ./internal/tui ./internal/tui/screen -run 'TestUX' -update     # regenerate
```

The default run renders every state twice and fails if the renders differ, and
fails if a witness file is missing. It does **not** compare with the stored
files, so a screen that changes on purpose does not break unrelated gates.
`-ux-check` is the strict comparison: it passes on the base commit and is
expected to fail wherever a task migrates a screen.

## Known defects witnessed

File names are `<state>.txt` in this directory; numbers are lines/height or
widest/width at the size given.

**UX-01: results lost when the screen is covered.** `app-list-help-delayed.txt`:
users list, `?` before the fetch lands, result delivered while Help is on top,
back: the list is still `Loading...` (step 4) and recovers only by manual `r`.
`app-dashboard-config-delayed.txt`: `c` on the dashboard during its ~20 fetches;
after the results land on the config screen and `esc`, every card and widget is
still `loading...`. Screen-level repro: `TestUXDelayedCompletion`.

**UX-02: delete and export prompts invisible.** `detail-user-delete.txt`,
`detail-user-export.txt`: the prompt is glued to the full-width viewport line,
so the view is 128 cells wide at 80 columns (148 at 100, 248 at 200) and
`cut-at-right` shows `Delete "user03"? y to confirm, any key to cancel` is the
text that is cut. Same at every size, including 200x50.

**UX-05: no shared height/width contract.**
- Title dropped (`OVERFLOW-H`) at every size: `detail-user*`, `detail-from-list`,
  `detail-user-long`, `dashboard`, `dashboard-loading`, `event-detail`,
  `help-from-*` (72 lines), `mfa-overview`, `recipe-run-plan`,
  `apple-payloads-list`, `list-users-filter` (filter bar not counted).
  Detail is 26/24, 32/30, 51/50.
- `form-user-create`, `form-user-edit`, `apple-payload-form`: overflow at 80x24
  (27/24), no windowing.
- Wider than the terminal at 80x24 (some also at 100): `dashboard` (81),
  `detail-user-assoc*` (113), `list-users-allfields` (160), `list-users-error`
  (86), `home-filter` (83, at every size), `list-users-filter` (83 at 80),
  `windows-policies-list`, `windows-csp-list*`, `windows-oma-uri-form`,
  `windows-registry-form`, `apple-policies-list`, `apple-payloads-list*`,
  `mfa-overview`, `password-policy`, `device-settings`, `recipe-param-form`.
- Footer wraps to 2 rows (while screens reserve 1): `list-*` and `detail-*` at
  80x24 and 100x30 (21 states, see `INDEX.txt`). At 80x24 `?:help` is pushed onto the
  second footer row.
- Unscrollable pages: `help-*` is 72 lines and `down` x100 changes nothing
  (top equals bottom at every size, also UX-09).

**UX-06: selection and state carried by colour alone.** In the ASCII profile
`list-users`, `list-devices`, `detail-user-assoc` show no marker on the selected
row (top and bottom frames differ only by the window). The TrueColor render in
`list-users.txt` shows the selection is a bold plus background SGR only. Domain
lists (`windows-*`, `apple-*`, `bundles-list`, `recipe-list`) use a `>` marker;
the generic table does not. Focus in forms is a `>` prompt per field with no
other indicator (`recipe-param-form`: top equals bottom).

**UX-09: help is static, incomplete, unscrollable.** `help-from-list`,
`help-from-home`: the same 72 lines regardless of screen; no entry for
Insights/Dashboard/domain screens' own keys.

**UX-27: domain screens re-implement list, filter and windowing.** Visible as
different markers, footers and overflow behaviour among `list-users`,
`windows-policies-list`, `windows-csp-list`, `apple-payloads-list`,
`apple-policies-list`, `bundles-list`, `recipe-list`, `patch-policies-list`,
`directories-list`.

**UX-30: footer is not driven by what is enabled (phantom hints).** From the
hint probe: standard keys are advertised on a list that is empty, failed or
still loading and do nothing: `list-users-404`, `list-users-empty`,
`list-users-error` (`c`, `e`, `a`), `list-nested-ad-rules` (`s`, `c`, `e`, `a`),
`detail-user-error` (`e`, `a`), `detail-user-assoc*` (`a` on the associations
tab), `password-policy` and `device-settings` (`space`). Also: `list-users-404`
shows a 404 as an empty list rather than an error (see `list-users-404.txt`);
`list-users` row 3 (CJK and emoji name) misaligns its columns (byte vs cell
width).

## Reachable screens

`TestUXConstructorInventory` pairs every `New*Screen` constructor in package
`screen` with the states below and logs any it cannot find.

Registry-reachable and generic: `NewHomeScreen`, `NewSubMenuScreen`,
`NewTablePickerScreen`, `NewInsightsFormScreen`, `NewDashboardScreen`,
`NewDashboardConfigScreen`, `NewListScreen`, `NewDetailScreen`,
`NewFormScreen` (create and edit), `NewHelpScreen`, `NewEventDetailScreen`,
`NewDirectoriesListScreen`, `NewDirectoryDetailScreen`, `NewMFAOverviewScreen`,
`NewPasswordPolicyScreen`, `NewDeviceSettingsScreen`,
`NewPatchPoliciesListScreen`, `NewPatchPolicyDetailScreen`.

Domain: `NewWindowsMDMPoliciesListScreen`, `NewWindowsMDMCSPListScreen`,
`NewWindowsMDMCSPShowScreen`, `NewWindowsMDMRegistryFormScreen`,
`NewWindowsMDMOMAURIFormScreen`, `NewAppleMDMPayloadsListScreen`,
`NewAppleMDMPayloadsShowScreen`, `NewAppleMDMPayloadsFormScreen`,
`NewAppleMDMPayloadsAuthoringScreen`, `NewAppleMDMPoliciesListScreen`,
`NewBundlesListScreen`, `NewBundleDetailScreen`, `NewBundleApplyScreen`,
`NewBundleStatusScreen`, `NewRecipeListScreen`, `NewRecipeParamFormScreen`,
`NewRecipeRunScreen` (plan mode), `NewBlankWorkflowAuthoringScreen`.

Non-registry states: nested detail by `Enter` (`detail-from-list`,
`patch-policy-detail`, `directory-detail`), `E` edit form from a detail
(`form-user-edit`), `c` dashboard config, a list taken over as a chooser
(`list-users-picker`, `ListScreen.AsPicker`), the synthesised AD translation
rules list (`list-nested-ad-rules`), `n` on the recipe list handing off to the
editor (`recipe-new-editor-handoff`; the editor is faked and recorded).

## Not covered

`NewAppleMDMMultiPayloadGuardScreen`, `NewAppleMDMPayloadsFormScreenForEdit`,
`NewWindowsMDMOMAURIFormScreenForEdit`, `NewWindowsMDMRegistryFormScreenForEdit`,
`NewWorkflowAuthoringScreen` (template-seeded): each needs a decoded policy or
template reached only mid-workflow. `NewRecipeRunScreen` in execute mode is not
run: it starts a goroutine, a pipe and `Program.Send`, which the harness only
records. Bundle apply/status beyond their error and prompt stages need a full
policy-template tenant fixture. Create/update/delete submissions are never
sent. The hint probe reads the footer at 200x50 only; keys that wrap off or
are cut at 80/100 columns are not probed, and hints printed in a screen body
(not the status bar) are not parsed.

## Determinism and isolation

The harness (`internal/tui/screen/uxfixture_test.go`) sets a temp `HOME` and
config dir, no credentials, `NO_COLOR`, `TZ=UTC`, an ASCII lipgloss profile, a
fixed locale and East-Asian-width setting, and points every host override at the
reserved `uxfake.invalid`. API clients use an in-memory `http.RoundTripper`
(no socket); a request to any other host fails the test. The clipboard,
bookmark store, editors, recipe dispatcher, LLM client and `Program.Send` are
fakes that record into a side-effect log shown at the end of each witness. The
only wall-clock dependence left is in production code: the dashboard sparkline
weekday labels and device `lastContact` ages are derived from `time.Now`, so
the harness normalises them (same-width placeholders) instead of injecting a
clock.
