# jc TUI: UI/UX review

**Current state**

- **Strengths:** The TUI covers a lot. There are about 70 home entries in 7 categories, and beyond plain CRUD it has authoring flows (Apple/Windows MDM, bundles, recipes, workflows) and a multi-widget dashboard. Several hard lessons are already in the code: generation-guarded async fetches, `windowLines` scroll windows (KLA-480), `StandardKeysProvider`/`HelpProvider` so the footer only advertises keys that work, ranked home filtering, and plan-then-`y` stages in bundle apply and recipes. Test coverage of model logic is good.
- **Weaknesses:**
  - **Correctness.** Async results are lost when another screen is on top. The detail screen's delete and export prompts are drawn off-screen. A `read_only` profile can delete from the TUI.
  - **Layout.** Each screen hard-codes its own height arithmetic. At ordinary sizes (80×24, 100×30) titles get cut off, the footer wraps to two lines, and the help screen can't be scrolled.
  - **Look.** The palette is hard-coded hex tuned for dark terminals, with no adaptive colours. Selection in the shared table is shown only by background colour. Almost every heading uses the same cyan bold, so there is little visual hierarchy.
  - **Context.** You can't see which org, profile or region you're working in. There is no command palette or cross-resource jump.
  - **Admin workflow gaps.** No per-object actions (lock, reset MFA, bind/unbind), no multi-select, a filter syntax that rejects plain text, and lists that load every page before showing anything.
  - **Consistency.** Four domain lists hand-roll fixed-width tables. Only 7 of about 38 screens declare their keys to the footer. The same key means different things on different screens (`d`, `c`, `e`/`E`).

Evidence came from reading the code and from rendering screens through `App.View()` in a throwaway copy of the repo (`/tmp/jcreview`, using fake `fetch.*Msg` values and no API calls). The repo itself was not modified.

---

## Improvements

### UX-01: Async results are dropped when the screen isn't on top, so it stays "Loading..." forever
- **Category / priority / effort:** Functional · P0 · S
- **Problem:** `App.Update` sends every non-navigation message only to `nav.Current()` (`internal/tui/app.go:148-153`). `RefreshListMsg` is the only message broadcast to the whole stack (`app.go:131-145`).
  - So if you open Users and press `?` before the fetch returns, the `fetch.ListResultMsg` goes to the Help screen and is thrown away. When you go back, the list shows `⣾ Loading...` permanently. I reproduced this: push a ListScreen, push Help, deliver the result, pop, and the list still shows the spinner.
  - The spinner tick chain is lost the same way, so the spinner freezes.
  - The dashboard is the worst case. It fires about 20 fetches, and its `c` key pushes the config screen while they're in flight (`dashboard.go:479`).
- **Proposed change:** In `App.Update`, send every non-`tea.KeyMsg`, non-`WindowSizeMsg` message to every screen on the stack, the same way `RefreshListMsg` already works. Generation checks already discard results that don't belong to a screen. Spinner `TickMsg` values carry IDs, so other spinners ignore them. Add one test: push, push Help, deliver the result, pop, and assert the rows are rendered.
- **Risk:** Very low. Screens already ignore messages they don't own.

### UX-02: The detail screen's delete and export prompts are invisible
- **Category / priority / effort:** Functional / Safety · P0 · S
- **Problem:**
  - `DetailScreen.View` appends the delete prompt directly after `d.viewport.View()` with no newline (`detail.go:704-722`). The viewport pads its last line to the full width, so the prompt starts at column `width+1`. Bubbletea then cuts off lines wider than the terminal (`standard_renderer.go:241`). In the render at 100 columns, `Delete "jdoe"? y to confirm…` started at column 101 and was never shown.
  - The export prompt (`detail.go:721`) is cut off the same way.
  - The result: the user presses `d`, sees nothing happen, and the next key is consumed as yes or cancel.
- **Proposed change:** Add `"\n"` before the prompt and set aside a line for it in the viewport height. Better, move all confirmations into a shared `component.Confirm` modal (see UX-14).
- **Risk:** None.

### UX-03: The TUI ignores the `read_only` profile role
- **Category / priority / effort:** Functional / Safety · P0 · S
- **Problem:** `config.IsReadOnlyProfile()` is only checked by `jc mcp serve` (`internal/cmd/mcp.go:150`) and `jc multi` (`multi.go:143`). Nothing in `internal/tui` checks it, so on a profile marked `read_only` the TUI still offers `n`, `E`, `d`, bundle apply, device settings, password-policy writes and recipe runs. `jc tui` is classified `ClassInternal` (`classifications.go:786`), so `jc multi` gating doesn't help.
- **Proposed change:** Read the role once in `cmd/tui.go` and expose it as a package variable (for example `tui.ReadOnly`). Then:
  - `HelpKeys` stops advertising write keys.
  - The write handlers return a flash: "profile X is read-only".
  - `ReadOnlyInTUI()` (`registry.go:975`) returns true for everything.
  - The top bar shows a `READ-ONLY` badge (UX-04).
- **Risk:** This matches the documented behaviour of `mcp` and `multi`, so it isn't a policy change. Check `docs/AUTH.md` for the intended scope.

### UX-04: No org, profile or region context anywhere
- **Category / priority / effort:** Functional / Navigation · P0 · M
- **Problem:** The home title is the literal `"JumpCloud TUI"` (`home.go:547, 611`) and the dashboard title is `"Organization Dashboard"` (`dashboard.go:651`). The status bar shows only breadcrumbs and key hints (`component/statusbar.go`). AGENTS.md says the region moves all four host families, and an operator can easily be on the wrong one, but `api.CurrentRegion()` (`api/region.go:117`) and `config.ActiveProfile()` (`config/config.go:177`) are never shown. For MSP users with many profiles (`jc multi`), deleting in the wrong org is the most likely costly mistake.
- **Proposed change:** Add a one-line app header rendered by `App.View()`, similar to the k9s top bar: `jc · <profile> · <org name> · <region> · [READ-ONLY]`.
  - Get the org name from a single cached `/organizations` call at startup.
  - Colour the region (us neutral, eu/in highlighted) so a non-default region stands out.
  - Phase 2: a profile switcher (`P`) that sets viper's active profile, clears all caches (UX-21) and resets the nav stack to Home. Clients are already created per request from viper (`api.NewClient → ResolveActiveAuth`), so switching is feasible.
- **Risk:** A profile switch must reset the whole nav stack, or screens built for org A would show under org B's header.

### UX-05: No shared layout height contract, so screens overflow and lose their titles
- **Category / priority / effort:** Visual / Consistency · P0 · M
- **Problem:** Each screen guesses its own chrome height: list `-8` (`list.go:163`), detail `-3-2` (`detail.go:128`), associations `-14` (`detail.go:765`), insights `-12`, Windows policies `-7`, Apple payloads `-6`, plus `appChromeReserve = 2` (`scrollwindow.go:115`). These guesses break:
  - **Status bar wrap.** At widths under about 120 the footer is longer than the width and wraps to 2 lines (seen at 80 and 100 columns on list and detail), while every screen reserves only 1.
  - **Detail screen.** The tab bar (2 lines) and the extra AD/workflow hint lines (`detail.go:659-666`) aren't counted. The render was 32 lines on a 30-line terminal, so Bubbletea dropped the title.
  - **Form.** `FormScreen.View` has no windowing: 27 lines on a 20-line terminal (users create form).
  - **Help.** 72 lines with no scrolling. At 24 rows only the bottom third is visible, and Global/Navigation are never seen.
- **Proposed change:**
  1. `App` measures its own chrome (header from UX-04 plus the status bar, using `lipgloss.Height`) and sends screens a `WindowSizeMsg` whose `Height` is already net of chrome. Delete `appChromeReserve` and the per-screen magic numbers.
  2. `StatusBar` never wraps. It truncates the hints with `ansi.Truncate(…, "…")`, drops low-priority hints first, and always keeps `?:help`.
  3. Put Help and Form inside `viewport`/`windowLines`.
  4. Add a golden test that renders every registered screen at 80×24 and 200×50 and asserts `lipgloss.Height(view) <= h` and that every line is `<= w` wide.
- **Risk:** Many screens touched, but the changes are mechanical. Keep the KLA-480 `windowLines` behaviour.

### UX-06: Hard-coded dark-theme palette with no adaptive colours; selection invisible without colour
- **Category / priority / effort:** Accessibility / Visual · P0 (mono selection) / P1 (light theme) · S–M
- **Problem:**
  - `style.go:9-20` uses fixed hex values. `ColorText = #F9FAFB` (near-white) is the foreground for `NormalRow`, `FieldValue`, `FilterInput` and `ResourceName`, so on a light terminal theme the table rows and detail values are almost invisible.
  - `SelectedRow` is shown only by background colour (`#4C1D95`). `component.Table.View` adds no marker glyph (`table.go:131-135`). With `termenv.Ascii` (what `NO_COLOR` gives you) the cursor row is indistinguishable: in a monochrome render of the devices list after pressing `j`, there was no visible cursor.
  - The TUI also ignores jc's own `--no-color`, `JC_NO_COLOR` and `defaults.color` (`config.NoColor()`, `config.go:332`). Only the raw `NO_COLOR` env var works, through termenv.
- **Proposed change:**
  - Convert every colour to `lipgloss.AdaptiveColor{Light:…, Dark:…}`, or `CompleteAdaptiveColor` for 256/16-colour fallbacks.
  - Give `component.Table` a `▌`/`>` gutter on the selected row, plus `Reverse(true)` when the colour profile is Ascii. Home and submenu already use `"> "`.
  - In `cmd/tui.go`, call `lipgloss.SetColorProfile(termenv.Ascii)` when `config.NoColor()` is true.
  - Add `--theme`/`tui.theme` (dark/light/auto) only if needed. Auto detection through `lipgloss.HasDarkBackground()` is the default.
- **Risk:** Colour golden tests (if any) will churn.

### UX-07: The list filter rejects plain text
- **Category / priority / effort:** Functional · P1 · S
- **Problem:** `FilterBar.applyInput` treats anything without a `~` prefix as a filter expression (`filterbar.go:101-116`). `filter.Parse("alice")` returns `invalid filter "alice": expected format 'field=value'…`. Typing a name, which is what most admins will try first, produces an error. Other gaps:
  - Filters apply only on Enter, with no live narrowing of the rows already loaded.
  - Chips can't be removed one at a time. Esc clears everything (`list.go:232-236`), and that isn't hinted anywhere.
  - Field names aren't suggested.
- **Proposed change:**
  - Treat input without an operator as search; keep `~` as an alias.
  - Narrow the rows already loaded as you type (local substring match, like `tui.MatchRows`). Use the server-side `/search` or filter request only on Enter.
  - Backspace on an empty input removes the last chip.
  - Tab-complete field names from `Schema.Fields`.
  - Show `/ search · field:op:value filter · ⌫ remove chip · esc clear` under the input.
- **Risk:** The deliberate decision in `home.go:236-239` (j/k type letters in filter mode) should carry over here, and it does.

### UX-08: Lists load the whole tenant before showing anything, with a 30-second timeout
- **Category / priority / effort:** Performance · P1 · M
- **Problem:** `FetchV1List` and `FetchV2List` call `client.ListAll` with no `Limit` (`fetch.go:129-134, 216`). `ListAll` pages 100 at a time, one request after another, until it reaches `totalCount` (`api/v1.go:106-195`), all inside a 30-second context. A tenant with 10k users needs about 100 sequential requests, which can exceed 30 seconds and end in a raw `context deadline exceeded` error. The dashboard also pulls full `/systemusers` and `/systems` lists on every open and on every auto-refresh (`dashboard.go:207, 213`).
- **Proposed change:**
  - Fetch the first page (for example 100 rows) and render it right away, with a header like `Users (100 of 10,234)`.
  - Load more pages in the background, or when the cursor gets within N rows of the end. `ListOptions.Limit` and `TotalCount` already support this.
  - Show `loading more…` in the table footer.
  - On the dashboard, use `FetchV1Count` (limit=1) plus filtered counts (`suspended:eq:true`, `account_locked:eq:true`) instead of downloading every user to count them.
- **Risk:** Client-side sorting (`sortLocally`, `list.go:399`) only makes sense on complete data. Fall back to server sort, or show `sorted locally (partial)`.

### UX-09: The help screen is static, incomplete and can't scroll
- **Category / priority / effort:** Navigation / Consistency · P1 · M
- **Problem:**
  - `help.go:24-108` is a hard-coded list that covers Home, List, Detail, Form and Event Detail only. Dashboard (`tab`, `c`, `←→`), Recipes (`n`, `e`, `p`), MDM, bundles, workflow authoring and the insights form are missing.
  - Key descriptions now live in four places that drift apart: `keys.go` (`key.Binding` values with `WithHelp`, which nothing renders), `help.go`, the `StandardKeys()`/`HelpKeys()` strings, and the `Long` text in `cmd/tui.go:16-26`, which omits most keys.
  - `?` never opens on forms, because `FormScreen.TextInputActive()` always returns `!f.submitting` (`form.go:172`).
  - Toggle detection depends on `Title() == "Help"` (`app.go:73`).
- **Proposed change:**
  - Screens expose `KeyBindings() [][]key.Binding` (the `help.KeyMap` shape from bubbles).
  - The footer uses `bubbles/help` short view; the `?` overlay uses the full view. It is drawn as a centred, scrollable modal on top of the current screen (`lipgloss.Place`) rather than as a pushed screen, and lists the **current screen's** keys first, then global keys.
  - Replace the `StandardKeys`/`HelpKeys` strings with these bindings.
  - On text-input screens, open help with `ctrl+/` or `F1`.
- **Risk:** This replaces the `StandardKeysProvider` contract, which was designed on purpose (`nav.go:24-31`). Keep its rule that you only advertise keys the screen handles; only the mechanism changes.

### UX-10: The same key means different things on different screens
- **Category / priority / effort:** Navigation / Consistency · P1 · S
- **Problem:**
  - `d` opens the dashboard on Home (`home.go:298`) but deletes on Detail (`detail.go:257`).
  - `c` copies the ID on List/Detail, opens config on the Dashboard (`dashboard.go:479`), and copies JSON on Event Detail.
  - `e` exports on List/Detail but edits in Recipes; `E` edits on Detail.
  - `h`/`l` move columns on the Dashboard and in Associations, but only the arrow keys work on Home (`home.go:278-287`).
  - Dashboard widget focus (`tab`) highlights a widget, but `enter` on it does nothing (`dashboard.go:474-478`).
  - 39 domain-screen footers re-print `Esc back` in their own wording ("r retry · Esc back", "↑/↓ scroll · r refresh · Esc back") on top of the app's `esc:back ?:help`.
- **Proposed change:** Write a single key map and enforce it in `keys.go`:
  - `D` = delete, behind a confirm (capital for destructive keys, as lazygit does).
  - `e` = edit.
  - `x` or `ctrl+e` = export.
  - `y` = copy/yank the ID (k9s convention).
  - `g d` or `F2` = dashboard (or put it in the palette, UX-11).
  - `h`/`l` work everywhere arrows do.
  - Dashboard `enter` on a widget opens the matching filtered list (UX-24).
  - Remove the per-screen "Esc back" text and rely on the footer.
- **Risk:** Muscle memory for existing users. List the remap in the release notes and, for one release, keep the old key with a flash hint.

### UX-11: No command palette or quick jump
- **Category / priority / effort:** Navigation · P1 · M
- **Problem:** To reach a resource you go to Home, scroll the grid (at 80×24 the grid shows `… 55 more below`), or press `/` there. Other gaps:
  - The home filter doesn't search sub-menu children. Typing `google` returns only "Google EMM", not "Google Workspace", which is under Cloud Directories (`home.go:459` iterates `h.entries` only).
  - Matching is by substring, not fuzzy, so `grp` returns "No matching resources".
  - There is no way to jump to a specific object.
- **Proposed change:** A `:` (k9s) or `ctrl+k` palette, available on any screen that isn't taking text input:
  - Fuzzy-matches registry entries, including `SubMenu` children, plus screen actions ("Dashboard", "Switch profile", "Directory Insights: last 24h SSO").
  - Typing `@alice` or `user alice` queries the existing `/search/systemusers`, `/search/systems` and `/search/commands` endpoints (`registry.go` `searchEndpoints`) and opens the detail screen directly.
  - Remembers the last 10 destinations as "Recent".
  - Reuse `filterScore` (`home.go:479`) for ranking, or add `sahilm/fuzzy` (not in go.sum today). A small subsequence scorer is about 20 lines and needs no new dependency.
- **Risk:** None. This adds to the 3-column Admin Console grid (`docs/plans/2026-02-20-tui-menu-restructure-design.md`) and doesn't replace it.

### UX-12: Detail view is a flat key/value dump
- **Category / priority / effort:** Functional / Visual · P1 · M
- **Problem:** `renderFields` lists the default fields, then everything else alphabetically (`detail.go:310-355`), so `_id` lands in the middle of the list. Other problems:
  - Nested values are pretty-printed with a 2-space prefix that doesn't line up with the value column (in the render, `"configured": true` sits at column 4 while values start at column 16).
  - Long strings run off the right edge instead of wrapping (seen with `description`).
  - Booleans and timestamps are raw (`2024-01-02T03:04:05Z`, `true`).
  - No status line: a suspended or locked user looks the same as an active one.
- **Proposed change:**
  - A header card: name, ID (dimmed), and status pills such as `● Active` / `● Suspended` / `🔒 Locked` / `MFA ✓` for users, or `● Online 3m ago` / OS / agent version for devices.
  - Then sections: Identity / Status / Security / Attributes / Raw.
  - Wrap values to the viewport width with `lipgloss.NewStyle().Width(w-keyW)`.
  - Show timestamps as relative time with the absolute time dimmed.
  - Colour booleans semantically.
  - Indent nested JSON under the value column, or collapse it to `{…} 2 keys` and expand on `enter`.
  - Move `_id`/`id` to the header.
  - Section definitions can live next to `Schema.DefaultFields`.
- **Risk:** Per-resource sections need curation. Start with users, devices and groups and fall back to the flat view for the rest.

### UX-13: No per-object admin actions (lock, reset MFA, bind/unbind, run command)
- **Category / priority / effort:** Functional · P1 · L
- **Problem:** Detail only offers `E`/`d` (`detail.go:257-294`), and the Associations tab is read-only: there is no bind/unbind mutation anywhere in `fetch/`. Yet the CLI's top day-to-day tasks are single-object actions: `users lock/unlock/reset-mfa/expire-password`, `devices lock/restart/erase`, `graph bind/unbind`, `commands run`. The `ReadOnlyInTUI` comment says generic screens write "through … the associations tab" (`registry.go:969-973`), but that write path doesn't exist.
- **Proposed change:**
  - An actions menu (`.` or `A`) on the detail screen, listing the resource's verbs from `jc schema commands`, each labelled with its `jc:class` (`classifications.go`) so destructive actions are marked in red.
  - Associations: `a` adds by opening the target's `ListScreen.AsPicker(...)`, which already exists for exactly this (`list.go:337`). `D` removes. Both go through the same graph code `jc graph bind` uses.
  - Every action goes through the plan → confirm pipeline (UX-14).
- **Risk:** Destructive actions must keep the per-command classification. Don't invent a TUI-only gate; reuse `classifications.go`, in line with `docs/solutions/conventions/worst-case-capability-classification-2026-06-20.md`.

### UX-14: Mutation confirmations, plans and feedback are inconsistent
- **Category / priority / effort:** Functional / Consistency · P1 · M
- **Problem:** At least six hand-rolled confirm prompts behave differently:
  - Detail: `y`, and any other key cancels (`detail.go:215-222`).
  - Recipe list: `y`/`Y` (`recipe_list.go:167`).
  - Bundle apply, device settings and password policy: `y` only, with no capital Y.
  - Workflow authoring.
  
  The generic form submits with no preview, although edit mode already computes the changed fields (`form.go:374-412`). Bundle apply and recipes already have a proper plan stage, which is a good pattern. Feedback problems:
  - Delete flashes `"Deleted Users"`: the plural resource type, not the item (`detail.go:201-203`). Create/update flash `"Created Users"`.
  - All flashes are green (`statusbar.go:41`), including `"Export error: …"`.
  - Each flash starts its own 2-second clear timer (`app.go:123-129`), so an earlier timer can wipe a later message.
  - The status bar's `Loading` field is never set anywhere (dead code).
- **Proposed change:**
  - A shared `component.Confirm`: a centred modal with a red border for destructive actions, the target name, the `jc:class`, and the equivalent CLI command. It confirms with `y`, cancels with `n`/`esc`, and other keys do nothing (any key cancelling is risky).
  - For deletes of users or devices, require typing the name, like GitHub.
  - Form submit shows a diff plan first (`department: Engineering → Sales`), the same shape as bundle apply.
  - `FlashMsg{Text, Level}` with Info/Success/Warn/Error styles and a generation-matched clear.
  - Flash text names the object: `Deleted user jdoe`.
- **Risk:** The type-to-confirm step adds friction. Keep it only for the `destructive` class.

### UX-15: Forms
- **Category / priority / effort:** Functional · P1 · M
- **Problem:**
  - Labels are raw API keys (`enable_user_portal_multifactor`, `employeeIdentifier`), and the description appears only as the placeholder, which disappears once you type (`form.go:82`).
  - Array and object fields are skipped silently, with no "edit in CLI" note (`form.go:75-77`).
  - Validation stops at the first missing required field (`form.go:343`). That contradicts `docs/solutions/conventions/aggregate-validation-errors-2026-06-15.md`.
  - Integers are only checked on submit. Errors appear at the top, not next to the field.
  - `j`/`k` navigate on bool fields but type text on text fields (`form.go:241-262`), so the same key behaves differently depending on focus.
  - `enter` moves to the next field instead of submitting.
  - `esc` throws away a modified form without asking.
  - No scrolling (UX-05). Fields aren't grouped, so required fields can come after optional ones.
- **Proposed change:**
  - Humanised labels with the description shown as a dimmed line below the focused field.
  - Required fields first, with a separator line after them.
  - Errors collected per field and shown inline in red; the submit footer reads `3 problems`.
  - `tab`/`shift+tab` and arrows navigate; `j`/`k` always type.
  - `enter` on the last field submits.
  - `esc` on a modified form asks "Discard changes?".
  - A footer note: `N complex fields not editable here: jc users update --help`.
  - Consider `charmbracelet/huh` only if dependency cost is acceptable. The repo deliberately keeps its dependencies small (AGENTS.md "doubling the dependency tree…"), so the in-house form is probably the right choice.
- **Risk:** None.

### UX-16: Tables
- **Category / priority / effort:** Visual / Functional · P1 · M
- **Problem:** `component.Table` (`table.go`):
  - Truncates with `~` instead of `…` (`table.go:291`), and its `maxWidth <= 3` branch slices bytes (`s[:maxWidth]`, `:285`), which can break multibyte strings.
  - Measures column widths with `len()` (bytes), not display width (`:169, :181`).
  - Doesn't scroll horizontally. With `a` (all fields) on users, about 30 columns get squeezed to 4 characters each.
  - Has no position indicator (`12/340`) and no scrollbar.
  - Shows booleans as plain `true`/`false` and ISO timestamps raw.
  - Doesn't mark which columns are sortable. Local sort compares strings, so `"10" < "9"` (`list.go:399-430`).
  - The four domain lists hand-roll fixed-width tables (`nameW, templateW = 50, 36` in `windows_mdm_policies_list.go:361`, and similar in `apple_mdm_policies_list.go:356`, `apple_mdm_payloads_list.go:212`, `windows_mdm_csp_list.go:320`) using byte-slicing `truncateTUI` (`apple_mdm_payloads_list.go:284`). These overflow at 80 columns.
- **Proposed change:**
  - Extend `component.Table` with:
    - `ColumnSpec{Key, Title, MinW, Flex, Align, Render func(raw) string}` for per-column renderers: `✓`/`✗` for booleans, relative time, status pills.
    - Truncation with `ansi.Truncate` and `…`.
    - `←`/`→` horizontal scroll that keeps the first column frozen.
    - A footer `row 12 of 340 · sorted by username ↑`.
    - Numeric- and time-aware sort.
  - Move the four hand-rolled lists onto it.
- **Risk:** The column-width cache (`table.go:153-158`) must also key on the column list.

### UX-17: No multi-select or bulk actions in lists
- **Category / priority / effort:** Functional · P2 · L
- **Problem:** Lists act on one row at a time (`list.go`). The CLI's main batch features (`--from-file`, `--stdin`, `jc bulk …`) have no TUI equivalent, although "suspend these 12 users" and "add these devices to group" are common.
- **Proposed change:**
  - `space` marks a row (a `●` gutter) and `V` marks a range. The header shows `3 selected`.
  - Actions apply to the selection: delete, add to group (via `AsPicker`), export the selection, copy IDs (newline-joined, ready for `--from-file`).
  - Execution goes through one aggregated plan modal (UX-14) that reports failures per row, like CLI batch mode.
- **Risk:** Bulk destructive actions must follow the CLI's rules (batch requires force, and errors are collected per row).

### UX-18: Home grid is cluttered and inconsistent
- **Category / priority / effort:** Visual · P1 · S
- **Problem:**
  - Every entry has a suffix like `(13 ops)`, `(28 ops)` or `(read-only)` (`home.go:740-749`). An op count means nothing to an admin.
  - Names mix capitalisation: "Apple MDM custom MDM policies", "Security baseline bundles", "Windows registry policy" next to Title Case entries.
  - "Directories" and "Cloud Directories" sit side by side in User Management.
  - `style.Title`'s `MarginBottom(1)` renders a padded blank line, and the grid starts with another blank line (lines 2-3 of the render).
  - At 80 columns the home grid collapses to 1 column and shows 18 of 73 entries.
- **Proposed change:**
  - Drop `(N ops)`. Keep only a dim `ro` or `🔒` marker for read-only entries, and `›` for sub-menus.
  - Title Case every `DisplayName`.
  - Rename or merge the two "Directories" entries, or give Directories a description.
  - Use 2 columns at 80 or more with names truncated with `…`.
  - Show a one-line description of the focused entry at the bottom.
  - Allow collapsible category headers (`enter` on a header, or `z`).
- **Risk:** `home_labels_test.go` asserts labels and will need updating.

### UX-19: Typography and visual hierarchy
- **Category / priority / effort:** Visual · P1 · S
- **Problem:** `Subtitle`, `Category`, `FieldKey`, `TableHeader` and the chart titles are all cyan and bold (`style.go`). `Subtitle` is also used for key-hint footers (`mfa_overview.go:248-250`, `windows_mdm_policies_list.go:346`) and for the `… N more below` markers (`scrollwindow.go:88, 92`), so headers, hints and status text look alike. The detail tab strip is shown as `[Fields]  Associations` in breadcrumb styles (`detail.go:690-697`). The list header is `Users (40 of 1234 items)` in `Subtitle`, while Home and Submenu use `Title`.
- **Proposed change:** Define a type scale in `style.go`:
  - `H1`: screen title, primary colour, bold, no margin.
  - `H2`: section heading, bold, with an underline rule.
  - `Label`: dim.
  - `Value`: normal text.
  - `Hint`: muted, never bold.
  - `Badge`/`Pill`: small rounded background chips for status and counts.
  
  Render tabs as an underlined tab bar (`Fields │ Associations (6)`). Use `Hint` for every footer and scroll marker. Ban direct `lipgloss.Color("#…")` outside `style.go`; the grep is clean today, so add a lint test to keep it that way.
- **Risk:** None.

### UX-20: Error messages are raw and give no next step
- **Category / priority / effort:** Functional · P1 · S
- **Problem:** Lists, details and the dashboard show `err.Error()` verbatim (`list.go:183`, `detail.go:166`, `dashboard.go:1011`). A 401, 403, 429 or timeout gives no next step. `list.go:174-179` turns **any 404 into an empty list** ("No results"), which conflicts with `docs/solutions/conventions/absent-data-is-not-evidence-2026-09-21.md`: a wrong endpoint or a region mismatch looks like "nothing configured".
- **Proposed change:**
  - A shared `component.ErrorPanel` that maps `*api.APIError` status codes to a title and a remedy:
    - 401: "API key rejected. Run `jc auth login` or check `jc doctor`."
    - 403: "Your admin role can't read this."
    - 429: "Rate limited, retrying in Ns."
    - Network or timeout: "Can't reach <host> (region eu?)."
  - The panel always shows `r retry`.
  - Keep the 404 → empty behaviour, but show it as an explicit empty state, for example "No Google Workspace instance (API returned 404)", not plain "No results".
- **Risk:** The 404 handling is deliberate (`list.go:174` comment). This keeps the behaviour and only labels it honestly.

### UX-21: One fetcher and cache per screen
- **Category / priority / effort:** Performance / Consistency · P2 · S
- **Problem:** Five screens each call `fetch.NewFetcher()` (`list.go:65`, `detail.go:71`, `form.go:146`, `dashboard.go:165`, `insights_form.go:56`), so each screen has its own cache. Opening Users twice refetches everything, and the dashboard's user and device lists are never shared with the Users and Devices lists. Invalidation only works because form and detail pass their fetcher along by hand (`list.go:303`, `detail.go:289`).
- **Proposed change:** Create one `*fetch.Fetcher` in `cmd/tui.go` and inject it into screens through the registry or a small `screen.Deps`. Add stale-while-revalidate: show cached rows immediately with `↻ updated 25s ago` and refresh in the background. Show the time since the last fetch in list and detail headers.
- **Risk:** The cache must be cleared when the profile changes (UX-04).

### UX-22: Dashboard accuracy and labelling
- **Category / priority / effort:** Functional · P1 · S
- **Problem:**
  - **MFA:** "MFA Adoption" counts only `totp_enabled` (`dashboard.go:1044`). The MFA Overview screen counts TOTP, WebAuthn and push separately (`mfa_overview.go:25-26`), so the two screens report different numbers for the same org.
  - **User status:** `aggregateUsers` decodes `activated` but never uses it (`dashboard.go:1023-1048`), so users who haven't activated yet are counted as "Active".
  - **Policy compliance:** it samples only the first 5 policies (`maxDashPolicies`, `dashboard.go:63, 219`), but the title doesn't say so.
  - **Refresh:** `r` and auto-refresh clear every widget back to spinners (`dashboard.go:413-421, 455-466`) instead of keeping the previous values until new ones arrive.
  - **Events:** the "Events by Service" widget shows `0` bars while it is still loading (seen in the render).
- **Proposed change:**
  - Compute MFA from the same source as MFA Overview, or reuse that aggregation.
  - Add a "Pending activation" bar.
  - Title the compliance widget `Policy Compliance (first 5 of N)`, or fetch counts properly.
  - Keep previous values with a dimmed `↻` while refreshing.
  - Show `—` instead of `0` for metrics that haven't loaded.
- **Risk:** This touches the same "confident wrong answer" class described in the absent-data convention.

### UX-23: Dashboard should lead to action
- **Category / priority / effort:** Functional · P2 · M
- **Problem:** Widgets can be focused but `enter` does nothing on them (`dashboard.go:474-478`). Stat cards open the unfiltered list (`pushCardScreen`, `:529-544`).
- **Proposed change:**
  - `enter` on a bar opens the filtered list: Suspended → `users` with `suspended:eq:true`; Offline (>7d) → devices sorted by `lastContact`; Failed → policy statuses.
  - Add an "Attention" panel at the top showing locked users, devices offline for more than 30 days, failed policies, active alerts (the `alerts` resource exists) and expiring passwords, each one keystroke away.
  - Show the org name and region in the title (UX-04).
- **Risk:** None.

### UX-24: Breadcrumbs lose context
- **Category / priority / effort:** Navigation · P2 · S
- **Problem:** `DetailScreen.Title()` returns only the object name (`detail.go:86-91`), so the trail reads `Home > jdoe`, with no resource type. Form titles are `"New Users"`/`"Edit Users"` (`form.go:181-186`). Long trails aren't shortened, and the breadcrumbs compete with the key hints on the same line (UX-05).
- **Proposed change:**
  - Breadcrumbs move to the header line (UX-04) and are shortened from the left (`… > Users > jdoe`).
  - Detail title becomes `Users › jdoe`, or a singular resource name from a new `ResourceEntry.Singular` field (`New user`, `Edit user jdoe`).
  - `backspace` or `ctrl+o` returns to the previous screen, and `~` or `H` jumps straight to Home without popping screen by screen.
- **Risk:** Tests assert `Title()` values.

### UX-25: Clipboard copy fails silently and reports success
- **Category / priority / effort:** Functional · P1 · S
- **Problem:** `copySelectedID` and the detail screen's copy ignore the clipboard error (`list.go:455`, `detail.go:229`) and still flash `Copied: …`. Over SSH, or on Linux without xclip/xsel, nothing was copied. Exports always go to `~/Downloads` (`export.go:142`), which may not exist on servers.
- **Proposed change:**
  - Fall back to OSC 52 (`aymanbagabas/go-osc52/v2` is already in the module graph through lipgloss/termenv) and only flash success when a write actually succeeded.
  - Use `os.UserHomeDir()/Downloads` if it exists, otherwise the current directory, and show the full path in the flash.
  - Add `Y`: copy the equivalent `jc` CLI command for the current view (for example `jc users list --filter department:eq:Engineering --sort username`). This teaches the CLI and helps with runbooks.
- **Risk:** Some terminals block OSC 52. Report it as attempted, not guaranteed.

### UX-26: Loading and empty states
- **Category / priority / effort:** Visual · P2 · S
- **Problem:** Loading is `⣾ Loading...` on an otherwise blank screen (`list.go:515-519`, `detail.go:669-674`), with no elapsed time and no cancel. Empty is a bare `No results` (`list.go:528-531`), even when filters are active. Domain screens use different wording for the same states (`(no Windows custom policies)`, `(no payloads match)`, `No associations`).
- **Proposed change:**
  - A shared `component.Empty`/`Loading`: centred, with an icon and a context line, such as "No users match `department:eq:Sales`. esc clears filters · n creates", or "Loading users… 3.2s · esc cancel".
  - Show skeleton rows (dim `░░░`) at the table's column widths so the layout doesn't jump.
  - Wire cancel to a `context.CancelFunc` stored with the generation.
- **Risk:** None.

### UX-27: Domain screens duplicate list, filter and table logic
- **Category / priority / effort:** Consistency · P2 · L
- **Problem:** Seventeen screens each build their own `textinput.New()`, and about 10 domain list screens (Apple/Windows MDM, bundles, recipes, patch policies, directories, CSP catalog) each re-implement cursor, filter, scrolling, loading/error and the footer. Behaviour differs as a result: some support `g`/`G` and some don't; some window with `renderWindowed` and some use their own `height - 7`. Only 7 screens implement `HelpKeys`, 4 implement `StandardKeys`, and the rest print hints in the screen body.
- **Proposed change:** Extract a `component.PickList[T]` (items, columns, filter func, a `Render` per row, and `OnEnter`) that owns cursor, filter, windowing, empty/loading/error states and key bindings. Move the domain lists onto it over time; the Windows/Apple policy lists are the obvious first pair. Then UX-05, UX-09, UX-16 and UX-26 only need fixing in one place.
- **Risk:** Large refactor. Do it one screen at a time, with golden renders taken before and after.

### UX-28: Bookmarks only cover resource types
- **Category / priority / effort:** Functional · P2 · S
- **Problem:** `b` bookmarks a home entry (`home.go:497-519`). You can't pin a specific user, group or saved filter. Bookmarks are a flat list above the grid, with no order control. Saving bookmarks ignores the error (`home.go:513`).
- **Proposed change:**
  - Allow bookmarks of `(resource, id)` and `(resource, filters)` from the list and detail screens.
  - Show them in the palette (UX-11) and in a Home "Pinned" row.
  - Flash when a save fails.
- **Risk:** Config schema change (`tui.bookmarks`), so migrate the existing string keys.

### UX-29: Associations tab usability
- **Category / priority / effort:** Functional / Visual · P2 · S
- **Problem:**
  - Target types are shown as chips with a separate `h/l: change target type` hint line (`detail.go:731-743`).
  - The table shows `type`/`id` until names resolve.
  - Its height is a guess (`d.height - 14`).
  - Tabs show no counts.
- **Proposed change:**
  - A tab strip with counts (`Groups (4) │ Apps (12) │ Devices (2)`), fetched in parallel when the tab opens.
  - Name column first, IDs dimmed.
  - `enter` drills in (this works already).
  - `a` and `D` add and remove (UX-13).
- **Risk:** Parallel count requests add API calls. Do them lazily or cap them.

### UX-30: Status bar and footer design
- **Category / priority / effort:** Visual · P2 · S
- **Problem:** The footer is a single line holding breadcrumbs on the left and up to 10 hints on the right (`app.go:177-197`, `statusbar.go:25-57`). It wraps at 80–100 columns and puts screen-specific keys before `·`.
- **Proposed change:** Use two zones, like lazygit and gh dash:
  - A top header: app name, profile/org/region, breadcrumbs, and a loading indicator on the right.
  - A bottom key-hint bar in `key desc` pairs, with the key in an accent colour and the description dimmed. Priority-ordered and truncated, ending with `? more`.
  - Flashes appear in the bottom-right as coloured toasts (UX-14).
- **Risk:** Overlaps UX-04, UX-05 and UX-09. Implement them together.

### UX-31: Terminal integration
- **Category / priority / effort:** Visual · P2 · S
- **Problem:** No `tea.SetWindowTitle`, no mouse support, and no suspend (`ctrl+z`) (`cmd/tui.go:39`).
- **Proposed change:**
  - Set the window title to `jc · <profile> · <screen>`.
  - Opt-in mouse support (`tui.mouse: true` → `tea.WithMouseCellMotion()`) for wheel scrolling and clicking rows.
  - Handle `ctrl+z` with `tea.Suspend`.
- **Risk:** Mouse capture interferes with selecting text in the terminal, which is why it should be opt-in.

### UX-32: Unicode glyphs with no ASCII fallback
- **Category / priority / effort:** Accessibility · P2 · S
- **Problem:** The braille spinner (`spinner.Dot` in 6 screens), sparkline blocks (`sparkline.go:13`), `░`/`█` bars (`barchart.go:92-93`), `▸`, `…` and `→` all assume a font with full Unicode coverage. Screen readers read braille spinners aloud as noise.
- **Proposed change:** A `style.Glyphs` set chosen at startup: Unicode by default, ASCII when `TERM=linux`, under `JC_TUI_ASCII=1`, or with the Ascii colour profile (`spinner.Line`, `#`/`.` bars, `>`, `...`). Also consider a `--plain`/`tui.plain` mode: no colour, no box borders, static `Loading…` text instead of the spinner, and every state written out in words.
- **Risk:** None.

### UX-33: Insights and Event Detail
- **Category / priority / effort:** Functional · P2 · S
- **Problem:** The Insights form offers only 5 fixed time ranges and a free-text event type (`insights_form.go:20, 41-44`). There is no follow mode. You can't go from a user or device detail to "their events".
- **Proposed change:**
  - Add an `i` key on user and device detail screens that opens Insights pre-filtered to that object (`initiated_by.username` or `system.id`).
  - Suggest event types from a known list, as `jc insights` does.
  - Add a live follow mode (`f`) that polls every N seconds and highlights new rows, as k9s does with logs.
- **Risk:** Insights rate limits. Keep the polling interval at least 10 seconds.

---

## Quick wins (S effort, high value)

UX-01, UX-02, UX-03, UX-06 (selection gutter and `config.NoColor()` part), UX-07, UX-14 (flash levels and item names only), UX-18, UX-20, UX-22, UX-25

## Suggested phases

1. **Phase 1: correctness and safety (about 1 sprint).** UX-01, UX-02, UX-03, UX-25, UX-22, UX-20, plus the `StatusBar` truncation part of UX-05. Each is small and testable, and each removes a "wrong or invisible" state.
2. **Phase 2: layout and visual foundation.** UX-05 (chrome-net heights and the golden size test), UX-06 (adaptive palette), UX-19 (type scale), UX-30 + UX-04 (header bar with profile/org/region and breadcrumbs), UX-18, UX-32.
3. **Phase 3: shared components.** UX-16 (Table v2), UX-26 (Empty/Loading/Error), UX-14 (`Confirm` modal and plan diff), UX-09 (help from key bindings, rendered as an overlay), UX-10 (key map), then UX-27 (`PickList`, moving domain screens over gradually).
4. **Phase 4: admin power features.** UX-11 (palette and object jump), UX-07 (live filter), UX-08 (progressive paging), UX-21 (shared cache with stale-while-revalidate), UX-12 (rich detail), UX-13 (actions menu and bind/unbind), UX-23 (actionable dashboard), UX-15 (forms).
5. **Phase 5: polish and extras.** UX-17 (multi-select bulk), UX-24, UX-28, UX-29, UX-31, UX-33, and profile switching from UX-04.

I didn't check anything against a real JumpCloud tenant or a real terminal (rendering went through `App.View()` with fake messages, in `/tmp/jcreview`), and most domain screens (MDM, bundles, recipes) were only skimmed. UX-10 (key remaps) will break existing users' habits, and UX-09 replaces the deliberately designed `StandardKeysProvider` contract, so both need a decision from the owners before work starts.