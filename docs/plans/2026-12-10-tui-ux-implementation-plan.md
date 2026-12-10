# jc TUI overhaul — dispatch plan

**Decision:** Implement all 33 items in [the review](2026-12-10-tui-ux-review.md), including the new binding contract and key remaps. The user-facing invariant is stronger than interface compatibility: **if a hint is visible, pressing that key in that state must do what the hint says**. Read-only and unconfirmed writes must fail even when invoked without a keypress. This is an execution plan, not a record of passing implementation tests.

## Dispatch rules

- Opus dispatches only **Terra** (`cx/gpt-6.1-terra`) and **Sonnet** (`cc/claude-sonnet-5-5`). Send each worker its task card **and these common rules**. Work from the preceding reviewed commit in separate git worktrees. Braced IDs in the DAG are siblings, not a sequence; every card in a wave depends on the previous R gate. R tasks depend on **all** siblings and own **no files**. Merge siblings in listed order on an integration branch; run gates on the merge, not just in each checkout. Return contract changes/paths/test results to Opus. If an edit falls outside ownership, stop; queue it for the owning task or serialize a handoff and rebase. Do not fix another sibling's compile errors by editing its files.
- Paths below are repo-relative; `U/` = `internal/tui/`, `S/` = `internal/tui/screen/`, `C/` = `internal/tui/component/`. Owning a named Go file includes its same-stem tests; a new test/helper must have the task's own prefix. No task owns another's fixtures. Compatibility adapters must keep each commit buildable (no switch of all constructors or struct fields in advance of callers). Do not release the intermediate integration branch.
- Use existing Bubble Tea v1 / Bubbles / Lip Gloss, standard library, existing ANSI/OSC52 modules. No new frameworks, fuzzy library, renderer upgrade or second CLI manifest. Only the final integrator reconciles direct/indirect module entries. Do not import `cmd` from `tui`, or `screen` from `tui`; inject at assembly. No new leaf command planned. For command changes, verify canonical paths and `internal/cmd/classifications.go` against both classification tests; use worst-case capability, not the label on a menu.
- Read AGENTS.md, docs/solutions/{conventions,design-patterns}: in particular **worst-case-capability-classification**, **aggregate-validation-errors**, **absent-data-is-not-evidence**, **empirical-gate-before-coding**, **cursor-paging-through-an-offset-helper**, **fetch-on-demand-catalog-licensing**. Prefer existing verified request builders/fixtures. Never guess an unsupported API field/operation or make a real JumpCloud call in tests. New wire contracts lacking evidence need a reviewed contract/fixture before enabling the capability. No live smoke tests, keychain, networked catalog download, clipboard or editor in CI; inject fakes, fake time and temp HOME/config.
- Screen migration checklist (part of every S/ brief): consume **content** size, measure local headings/tabs/prompts, keep focused line visible, remove duplicate chrome. Use semantic styles/glyphs, typed states and enabled bindings for the current mode; test behavior and render, not just strings. No single-letter globals while typing; modal owns input. Use session services before Init (including pushed, replaced, picker and directly jumped screens); no changes to models from Cmd goroutines. Names, errors, CLI previews, titles and payloads are untrusted terminal text: sanitize controls, redact secrets, size by **cells**, not bytes. Keep current tests for specialized workflows. Migrate one screen/state machine per commit.

## Verified against checkout f1e0726

Source inspection, not a new terminal/tenant benchmark. The review's render counts are examples, not expected line counts. Important corrections and scope changes:

| Items | Checked location and consequence |
|---|---|
| 01 | `U/app.go:39–51,84–153` sizes/updates only the current screen except the explicit refresh broadcast. But *not all messages are generation guarded*: e.g. `S/dashboard.go:78–79,410–424` timer, domain loaded messages and `S/recipe_run.go:128–147,271–281` program.Send. Even an owned mutation result can emit a pop that closes the wrong top. No blanket broadcast. |
| 02,05,30 | `S/detail.go:703–722,765` really does concatenate the Fields viewport and prompt, and subtract 14 for associations. `U/style/style.go` gives StatusBar a top border: one text row is **not** one rendered row. `S/scrollwindow.go:39–50,110–123` treats unknown height and budgets below three specially; don't simply subtract another constant. |
| 03,04,21 | `config/config.go:175–178,218–237,382–386,411–416` (under internal/) distinguishes persistent and session overrides; multi checks **ProfileRole(p)** (`internal/cmd/multi.go:137–147`), not IsReadOnlyProfile(). `U/registry.go:970–990` is a resource label, not authorization. `internal/api/auth.go:30–41` can choose the *first* visible org: unsafe attribution for MSPs. Credentials/org/region/endpoint overrides can outlive a profile change. There is no safe concurrent viper.Set switch. |
| 06,16,19,32 | `C/table.go:131–135,153–182,280–291`: selected style also uses bold/foreground, but there's no text marker; ASCII may strip all styles including reverse. Equal row/column counts don't imply equal widths. Chart structs and `S/dashboard.go:526,712,951,1129` use concrete lipgloss.Color; changing constants alone won't compile. `S/apple_mdm_payloads_list.go:284` truncateTUI has callers outside the four list screens. |
| 07,08,20 | `C/filterbar.go:80–118`: focused Esc blurs; outside it, `S/list.go:232–236` clears applied filters. All 404s currently clear rows (:174–179), not just missing integrations. Limit caps a **whole fetch**, not a resumable page (`internal/api/v1.go:39–57,106–122; v2.go:48–68`); V2 has no general total. V1 search has its own POST contract. Cache hit counts/keys aren't page metadata (`U/fetch/fetch.go:111–155`). |
| 09,10,23,24 | Exactly **6** production HelpKeys and **4** StandardKeys methods, not 7+4. Bubbles v1 help.KeyMap requires **both** ShortHelp() and FullHelp(), not KeyBindings() alone. `U/app.go:172–196` hardcodes root and esc/? hints regardless of text mode. `S/event_detail.go:154–172` already uses x for AI explain, checks JSON clipboard errors. Widget drill-down is UX-**23**, not 24; pushCardScreen is `S/dashboard.go:562–576`, not 529–544. Normal List→Detail already has List in NavStack.Breadcrumbs; direct/pivot jumps need missing context, not duplicate “Users › Users”. |
| 11–15,17,29 | `U/registry.go:123–136` has **three** search endpoints. Detail only reads associations; picker is `S/list.go:373` (pivot currently precedes callback). Graph writes exist in **cmd** (`graph.go:380ff`). Command is **users reset-password**, not expire-password; graph unbind and users lock are destructive, reset-mfa is mutating. `cmd/commands.go:452–528` cannot be assumed to preview just by passing a flag. Recipe-list y/Y confirms saving a **local copy** (:163–177,300ff); recipe_param.go:146–158 selects plan **or** run; recipe_run.go:106–146 executes on Init. Unlike bundle_apply this is not mandatory plan-then-y. Generic form handles passwords and resource transforms: never show raw secret diffs. |
| 18,25–28 | `S/home.go:80–90,459ff,506–522,735–750`: two columns start at **90**; not *every* entry has an ops suffix (virtual entries/menus differ); bookmark save error is ignored at **:521**. `S/export.go:136–159` already **creates** Downloads with MkdirAll; changing fallback is a location policy, not just fixing ENOENT. `S/list.go:300–304,341–356` passes fetcher to create form, not opened details. Existing `renderWindowed` is useful; don't turn complex editors/pagers into lists. |
| 22,31,33 | Manual dashboard reset is `S/dashboard.go:437–447`; :455–466 is navigation. MFA Overview counts **overallStatus** and five factors (:23–31,135ff); don't add factor counts. Dashboard already uses some cheap counts, still fetches full /systems and /systemusers (:186–219); status counts alone can't compute OS/connectivity. `cmd/tui.go:39ff` only opts into alt screen. `S/insights_form.go:234–272` caps results at 100. CLI insights query takes free text; reuse the documented DI catalog in `internal/workflow/eventtypes.go` as suggestions, **not** a whitelist. |

## DAG and effort

**39 dispatches: 16 Terra and 23 Sonnet (16 implementation/integration, 7 independent reviews).** Relative sizes are engineer effort, not elapsed days; L ≈ several independent M slices. Barriers are intentional for shared Go types and app.go ownership. Each R is a separate Sonnet dispatch.

| Wave | Predecessor → parallel tasks → barrier | Size / principal risk |
|---|---|---|
| 1. Identity & test seams | start → {1.1,1.2,1.3} → R1 | L · lost, duplicate or misdirected completions |
| 2. Session safety & render/data foundations | R1 → {2.1,2.2,2.3,2.4,2.5} → R2 | XL · bypass writes, double chrome, paging dialects |
| 3. Component contracts | R2 → {3.1,3.2,3.3,3.4,3.5} → R3 | L · help/handler drift, preview mistaken for execution |
| 4. Generic workflows | R3 → {4.1,4.2,4.3,4.4,4.5,4.6} → R4 | XL · stale selection, editor/shortcut collisions |
| 5. Screen migrations & actions | R4 → {5.1,5.2,5.3,5.4,5.5,5.6,5.7,5.8,5.9} → R5 | XL · many screens, domain regressions; largest parallel wave |
| 6. Session switching & terminal integration | R5 → {6.1,6.2,6.3} → R6 | L · late old-org traffic, terminal side effects |
| 7. Integration & release | R6 → {7.1} → R7 → ship | M · incomplete coverage or migration documentation |

**Cross-wave interfaces to freeze at review:** R1: frame lifetime, session consumer, plan identity, typed destination and dispatcher factory. R2: content-size semantics, session attachment, page/cache results and state rendering. R3: binding/leave hooks, confirmation model, column specs, pin schema and command display. R4: PickList callbacks, class-backed actions and destination resolver. If a producer and consumer in a wave need a new symbol not in its base, define the minimal interface in the preceding owning task and re-gate that base; do not introduce an undocumented sibling dependency.

**Gate shorthand (commands from repo root):** B = `go build ./... && go test -count=1 ./internal/tui/...`. R = B plus `NO_COLOR=1 go test -count=1 ./internal/tui/... && git diff --check <previous-wave-tip>..HEAD`. Replace the placeholder with the recorded SHA. Targeted gates below are additional where specified. A named new regression test must exist/run, not silently match zero tests.

**Every R brief includes:** read the combined diff and each card's acceptance/tests. Walk fake-input App.Update→View at **80×24 and 200×50**, normal and NO_COLOR/ASCII, including loading/error, scroll extremes, text entry, open modal, write/read_only wherever applicable. Compare rendered hints with the enabled dispatcher; actually press each advertised key on a reset fixture, include absent/disabled keys and no write on preview/cancel. Check measured line widths/heights, title/focus/confirm visibility and active profile context. Use W1 baseline witnesses for legacy defects on *unmigrated* screens only; no new regressions or waivers for a migrated screen. Return pass/block, commands, size/mode, file:line and repro; no edits. Owners fix, remerge and repeat gate before advancing.

## Wave 1 — establish the boundaries

**T-1.1 · Deliver results to the originating screen · UX-01. Terra** — Bubble Tea command routing spans model and runtime.
- **Owned files:** U/{app,nav,routing}.go, S/{recipe_run,workflow_authoring,recipe_editor,apple_mdm_payloads_authoring}.go and routing-specific tests. **Depends on:** none.
- **Brief:** Give each mounted frame a never-reused ID and session epoch. Scope commands from Init, Update, resize and their follow-ups (including nested tea.Batch child results); deliver model messages to that frame even when covered. Distinguish engine commands (Quit, ExecProcess, Sequence, timers) from data: don't swallow or re-run engine messages. Tag at producer/callback where wrapping is opaque, including Program.Send. Provide mount/cover/reveal/dispose hooks (suspend periodic polling on cover, still accept already-issued results). Keep input/focus/mouse at the front, deliberate resource invalidations explicit. Origin-check pop/push/replace/flash: a covered frame may update data, not pop Help or launch an editor; apply/defer a valid transition only for its owner. On unmount discard stale results, release pipes/ticks/cancels; no orphaned goroutine or off-loop model mutation.
- **Acceptance:** actual List→Help→delayed list→back shows rows; two identical screens, dashboard→config→result/tick, replace/pop before result, batch flash+refresh+pop in either order, editor and recipe completion all tested; no duplicate request or spinner loop.
- **Gate:** B and `go test -race ./internal/tui/...`.

**T-1.2 · Session and capability boundary · UX-03/04/13/14/21. Terra** — policy and dependency direction are cross-cutting.
- **Owned files:** U/session.go, new U/session/ leaf types, internal/cmd/{tui,tui_session,tui_recipe_dispatch,classifications,annotations_test}.go, docs/AUTH.md. **Depends on:** none.
- **Brief:** Assemble immutable effective profile, org ID, region/host override provenance, role, shared fetcher and class lookup at startup. Publish a small typed destination value (resource, optional ID/query/sort/Insights scope) so W4 producers/consumers can implement it independently. Provide a small injectable session-consumer hook (wired by T-2.2); constructors remain usable with fakes. Move recipe dispatcher assembly to an isolated cmd/tui_recipe_dispatch.go factory for W5. Define an allowlisted action descriptor (canonical CLI argv/path, stable target IDs, class, redacted preview), policy check and single-use authorization tied to plan/targets/epoch. Distinguish local files and safe POST searches from tenant writes. A missing session/class for a tenant write fails closed; no mutable package-global ReadOnly. Inject lookup from commandClass, never trust a caller-supplied class. Reclassify the write-capable launcher from internal to destructive under worst-case convention; document consequence for multi, test unknowns, both class lints and read_only; this annotation alone is not the runtime guard.
- **Acceptance:** read permitted, unknown/write denied before execution, token can't replay/cross profile or target, local bookmark still allowed.
- **Gate:** B and `go test ./internal/cmd -run 'Class|TUI|Multi'`.

**T-1.3 · Offline render/interaction harness · UX-01/02/05/06/09/27/30. Sonnet** — fixture and characterization work.
- **Owned files:** new S/uxfixture_test.go, U/uxbaseline_test.go (external package if importing screen), S/testdata/ux-before/. **Depends on:** none.
- **Brief:** Build fixture model drivers for keys, delayed completions, resizes and snapshots without running real Init I/O; permit scoped fake transports and record side effects. Capture representative current generic and domain states before migrations, with focus at both ends, monochrome plus wide; enumerate known overflows/phantom hints as baseline witnesses, not permanent desired goldens. Inventory all reachable constructors including non-registry states (editor, pickers, nested detail).
- **Acceptance:** runs twice identically at 80×24/100×30/200×50, refuses nonfake network, deterministic clock/locale, no HOME/keychain touched.
- **Gate:** `go test -count=2 ./internal/tui/...`.

**R1 · UX-01/02/03/04/05/06/09/13/14/21/27/30 · Sonnet** — independent characterization/safety check.
- **Owned files:** none. **Depends on:** T-1.1–1.3.
- **Brief:** Apply common R brief; reproduce delayed covered and popped result with fake inputs; inspect command identity, class injection and secret handling.
- **Acceptance/gate:** R and `go test -race ./internal/tui/...`; record pre-migration exceptions by screen.

## Wave 2 — make unsafe or invisible work impossible

**T-2.1 · Guard existing writers and unblock visible prompts · UX-02/03/14. Terra** — bypasses exist outside generic CRUD.
- **Owned files:** S/{list,detail,form,bundle_apply,device_settings,password_policy,workflow_authoring,recipe_list,recipe_param,recipe_run,apple_mdm_payloads_form,apple_mdm_payloads_authoring,windows_mdm_oma_uri_form,windows_mdm_registry_form}.go, U/fetch/mutation.go, S/write_guard*.go. **Depends on:** R1 (session policy).
- **Brief:** Trace every API write and recipe entry point; itemize guarded sinks in a table-driven test. Add session-consumer methods, denial at invocation **and immediately before execution**, including direct form/recipe Init, batch/authoring, custom verbs and nested callbacks. Use an interim measured plan pane + explicit confirmation where no real preview exists until T-3.2/T-4/T-5 replace the presentation. Enforce type-name on user/device deletes (ID when unnamed); no naked y, --force or direct push bypass. Make export format choices and delete plan visible on both detail tabs; shrink viewport for them. Legacy write hints/handlers suppressed under read_only; direct attempts explain which profile blocked them. Preserve local operations and permitted previews.
- **Acceptance:** fake write spies count zero for read_only, plan, edit-after-plan, cancel, replay and arbitrary keys; one for valid confirmed plan. No unredacted passwords. Test at 80×24/100×30.
- **Gate:** B and `go test -race ./internal/tui/{fetch,screen}`.

**T-2.2 · Shell layout and identity · UX-03/04/05/14/24/30. Terra** — one shell owns all height arithmetic and session attachment.
- **Owned files:** U/{app,nav,layout}.go, C/{header,statusbar}.go, S/{scrollwindow,home,home_fit_test}.go, internal/cmd/tui.go. **Depends on:** R1.
- **Brief:** Install T-1.2 session before sizing/Init on every mount, including initial Home. Use the consumer hook declared in W1 without type-asserting to concrete screen types or depending on sibling code. One bounded header (jc, profile, verified org or ID/unknown, region in text, READ-ONLY, shortened breadcrumb, activity) and one bounded priority hint/toast bar. Load org once per session asynchronously using existing org contract; match effective ID or sole unambiguous org, failure isn't an empty org. Measure **rendered** chrome incl. borders, not separator guesses; send remaining width/height on initial/push/replace/pop/resize, allocate local chrome from actual lines. Remove appChromeReserve in helper and home; honor unknown initial size vs genuinely tiny size; preserve KLA-480 focus if markers don't fit. Define reusable measured body/modal bounds for callers. Use typed severity + monotonic flash ID; stale clear ignored. Drop whole low-priority hints before truncating; reserve active help key, not a literal '?' in every mode.
- **Acceptance:** fake size spy receives net size once, narrow footer never wraps, live status never obscures confirm, A's timer can't clear B, no profile lookup blocks keyboard.
- **Gate:** B and `go test ./internal/tui/... -run 'Resize|Chrome|Flash|Home|StatusBar'`.

**T-2.3 · Theme, typography and glyph inventory · UX-06/19/32. Terra** — chart color types and renderer profiles change together.
- **Owned files:** U/style/*, C/{barchart,sparkline,statcard,progress}.go, S/dashboard.go, new internal/cmd/tui_appearance.go. **Depends on:** R1.
- **Brief:** Introduce semantic adaptive tokens (H1 no margin, H2 rule, Label/Value, nonbold Hint, status Badge), glyph/spinner set and standalone startup configurator for T-3.1 to call. Keep aliases until screens migrate. Replace concrete color types/empty-string sentinels where necessary. Auto light/dark; config.NoColor() selects ASCII profile, TERM=linux or JC_TUI_ASCII=1 selects ASCII glyphs; provide config-only tui.plain for no borders/color and static loading. Inventory glyphs (tabs, arrows, charts, ellipses, markers); labels/selection never color alone. Avoid machine-global renderer mutations during parallel tests.
- **Acceptance:** fake dark/light/16-color/mono contexts, no raw hex outside style (source guard), no braille/box art/animation in plain.
- **Gate:** B and `NO_COLOR=1 go test -count=1 ./internal/tui/...`.

**T-2.4 · Shared cache, cancellable fetch, page protocol · UX-08/20/21/26/29/33. Terra** — API pagination and cache races.
- **Owned files:** U/fetch/{cache,fetch,page*}.go (not mutation), internal/api/{v1,v2,insights}.go and new per-page helpers/tests there. **Depends on:** R1.
- **Brief:** Add one-page results (rows, optional known total, continuation, complete, fetchedAt, query generation); factor existing V1 skip/POST search and V2 wrapped/Link/verified skip behavior without changing CLI ListAll semantics. Validate continuation origin, stop repeated pages/tokens; no generic skip for opaque cursors/custom ListFunc. Provide bounded complete-result adapter for nonpageable endpoints with honest progress; retain special detail-via-list. Cache data, detail, metadata and time in the session, key by effective identity/query/fields/order/page; never sort cached shared slices in place. Fresh hit immediate, stale while revalidating, manual refresh bypass; scope invalidation to resource/dependent associations/dashboard, prevent old pending loads from refilling after invalidate/switch. Store request contexts/cancels per operation; bounded requests, distinguish timeout, rate limit, cancellation. Add verified filtered V1 counts, real retry timing where available.
- **Acceptance:** fake 10k V1 delivers first 100 without second call, V2 unknown total/links and duplicate-page stop, search fields, malformed wrappers, slow canceled refresh, stale detail and two tenants with identical IDs.
- **Gate:** B and `go test -race ./internal/{api,tui/fetch}`.

**T-2.5 · Shared truthful states · UX-20/26. Sonnet** — bounded components with known error types.
- **Owned files:** new C/{empty,loading,errorpanel}.go. **Depends on:** R1.
- **Brief:** Implement composable centered Empty/Loading/ErrorPanel taking bounded size, elapsed time/clock, active filter, skeleton widths and available actions (callbacks/bindings injected, no fake keys). Map errors.As(APIError) for 401 auth/login/doctor, 403 permissions, 429 with actual retry delay only when scheduled, timeout/network with sanitized host/region. Known unconfigured integration 404 explicitly named with status; unknown 404 is actionable error, not zero records. Mark canceled requests separately. Plain mode text supplied by caller; no independent timer loop in View.
- **Acceptance:** narrow, long errors, nil/no retry capability and read_only empty states neither overflow nor advertise fictitious r/n; preserve useful error cause without credentials.
- **Gate:** `go test ./internal/tui/component -count=1`.

**R2 · UX-02–06/08/14/19–21/24/26/29/30/32/33 · Sonnet** — independent combined safety/render check.
- **Owned files:** none. **Depends on:** T-2.1–2.5.
- **Brief:** Common R brief plus direct-confirm/cancel tests for every existing writer, size spy, sample profile mismatch and concurrent cache invalidation. Ensure scoping/fallback doesn't break old constructors in production.
- **Acceptance/gate:** R and `go test -race ./internal/{api,tui/...}`.

## Wave 3 — publish components before migrating consumers

**T-3.1 · Binding dispatcher, contextual help & key migration · UX-05/06/09/10/19/24/30/32. Terra** — app input precedence is the help contract.
- **Owned files:** U/{keys,nav,app,bindings}.go, new U/binding/ leaf types, C/{helpmodal,statusbar}.go, S/help.go, internal/cmd/{tui,tui_terminal}.go. **Depends on:** R2.
- **Brief:** Call appearance setup before constructing models. Implement active bindings with handler + enabled predicate/short priority per mode; use key.Matches on those very bindings for dispatch and expose help.KeyMap projections. App-owned, centered scrollable overlay inside content bounds, screen groups first then active globals; F1 even in text, '?' literal in text/typed confirmation; close restores focus/draft, underlying results continue. Route modal before globals (except ctrl+c); ctrl+o back and H Home in browse only, respecting dirty-leave/ongoing work. Add shell extension points for palette, session switch, terminal commands and mouse coordinate translation for later tasks; no advertised uninstalled action. Factor the existing program options into internal/cmd/tui_terminal.go now (alt screen only), ready for T-6.2 without another cmd/tui.go edit. Keep old key-map symbols dispatch-compatible until each caller migrates; use separate new bindings, never silently reinterpret e in legacy screens. Replace hardcoded cmd Long with pointer to contextual help. During rollout, an unmigrated screen gets **only installed, app-handled globals**, not a parsed legacy string or universal Esc; leave old interfaces temporarily for build compatibility.
- **Acceptance:** fallback without provider, picker/empty/loading/readonly/form/help/confirm states tested; no advertised no-op, reachable help suffix survives width squeeze.
- **Gate:** B and `go test ./internal/cmd -run TestTUICmd`.

**Key contract for all downstream cards:** D delete (D on Associations explicitly *remove link*, never delete object); e edit; **ctrl+e** export in export-capable browse modes (x remains Event Explain, not export; don't steal Apple form's ctrl+e editor); y yank ID, y on event labeled “copy JSON”; Y copy equivalent CLI where valid; **F2** dashboard; h/l alongside horizontal arrows outside text; use a named settings action (e.g. comma) on Dashboard. Safe, unadvertised aliases + migration flash for one release (c→y, E→e, d→F2 on Home, c→settings on Dashboard). Old destructive d only teaches D, **never executes**; e can no longer mean export where e edits: do not dual-dispatch, teach ctrl+e in help/notes. Keep filter j/k literal, y only confirms inside explicit modal. Check exact chord support via tea.KeyMsg on supported terminals; F1 is the help fallback, not a promise that ctrl+/ decodes everywhere.

**T-3.2 · Plan/confirm modal · UX-02/03/13/14/15/17. Terra** — safety model reused by every writer.
- **Owned files:** new C/{confirm,planview}.go, U/session/plan*.go. **Depends on:** R2.
- **Brief:** Present a bounded, scrollable plan with verb/class, effective target/org, sanitized argv and field diff; destructive border and textual warning, stable IDs/selection and count, secrets changed/not shown. Separate display and execute capability. Require full matching name for user/device delete, then explicit affirmation; bulk equivalent uses deliberate typed target/count phrase. Other confirmations y, n/Esc, unrelated key inert. Focus stays trapped; leave/switch/edit invalidates plan, repeat confirmation inert. Expose simple variant for discard/local overwrite; don't classify file writes as tenant deletes.
- **Acceptance:** 80×24 long plan's target and decision always visible, invalid/mismatched/replayed token or session causes zero writes, affirmative callback once; plain rendering.
- **Gate:** B and `go test ./internal/tui/... -run 'Confirm|Plan|ReadOnly'`.

**T-3.3 · Table v2 · UX-06/16/17/19/26/27/31/32. Terra** — width, data identity and selection are shared foundations.
- **Owned files:** C/table*.go. **Depends on:** R2.
- **Brief:** Add typed column specs (stable key/title/min/flex/alignment/renderer/sort type), existing columns/Rows adapter, display-cell widths and safe grapheme/ANSI truncation, first column frozen with horizontal scroll, row position/sortable glyph and sort direction, vertical position marker. Reserve visible focus and distinct mark gutters, including in mono. Optional raw numeric/time/boolean comparators, relative+semantic formatters, stable missing-value ordering, immutable inputs. Cache widths by column identity/order, data revision, width/gutters/theme; intersect scrolling with body budget and provide row-at-coordinate for opt-in mouse.
- **Acceptance:** same-sized new columns/data invalidate cache, 30 columns, 1–3 cell widths, CJK/combining/emoji and ASCII, 2 before 10, cursor stays visible; old consumers compile.
- **Gate:** `go test ./internal/tui/component -count=1 && go build ./...`.

**T-3.4 · Clipboard/export and CLI display seam · UX-14/25. Sonnet** — isolated IO adapter.
- **Owned files:** S/export.go, new S/{clipboard,cli_equivalent}.go, S/list.go (move existing clipboard seam, no new list flow yet). **Depends on:** R2.
- **Brief:** Return typed success/error/OSC52-attempt feedback from injected native clipboard and terminal-only OSC52 fallback using already-resolved module. Write via controlled terminal output, not redirected stdout or View; no raw control sequences from data. Only native success says copied; failed/blocked/unknown transfer never claims success. Prefer existing Downloads directory else absolute cwd; keep private atomic temp+rename and report full path/errors. Format real read-only CLI argv safely (nested group paths, escaped filter/search/sort, effective profile); no Y for an inexpressible view, secrets or invented flags.
- **Acceptance:** injected failure/TTY/non-TTY and temp directory tests; no OSC payload in logs/goldens.
- **Gate:** B and `go test ./internal/tui/screen -run 'Clipboard|Export|Equivalent'`.

**T-3.5 · Scoped pin storage · UX-04/28. Sonnet** — config-format migration with fixtures.
- **Owned files:** internal/config/{config,tui_pins}.go. **Depends on:** R2.
- **Brief:** Support ordered typed resource/object/query pins with stable identity, serializable validated filter/sort and no credentials. Scope object/filter pins by effective profile+org/region; old string resource pins remain readable, preserve order and deduplicate; preserve original config/legacy keys on failed or partial migration. Avoid leaking object names across sessions. Provide load/save returning errors to caller.
- **Acceptance:** temp config round-trip for legacy/mixed/new data, corruption, same ID in two orgs, unwritable file and restart; no partial overwrite.
- **Gate:** `go test -count=1 ./internal/config && go build ./...`.

**R3 · UX-02–06/09/10/13–17/19/24–28/30–32 · Sonnet** — independent component contract check.
- **Owned files:** none. **Depends on:** T-3.1–3.5.
- **Brief:** Common R brief; check alias collision table, input priority/help in typed confirmation, cell width and empty binding fallback, no local data leaks on failed pin migration.
- **Acceptance/gate:** R and `go test ./internal/config ./internal/cmd -run 'TUI|Bookmark|Pin'`.

## Wave 4 — establish the screen patterns

**T-4.1 · PickList[T] · UX-05/07/09/16/26/27/31. Terra** — reusable focus/selection model, not another set of per-screen footers.
- **Owned files:** new C/picklist*.go. **Depends on:** R3 (Table, states, bindings).
- **Brief:** Compose Table v2 with typed items, ID, columns or row renderer, searchable text, optional section labels, OnEnter and scoped actions. Own cursor/window, filter input, loaded/error/empty states and hit testing; never call network, navigate or authorize in View. Keep model state when caller changes items; clamp or restore by ID. Hand back intents/events so complex domain workflows remain in screens; leaf component must not import parent tui (use leaf binding types or Bubbles directly).
- **Acceptance:** generic string picker and grouped policy picker tests, type j/k while filtering vs navigate while browsing, g/G, Enter callback exactly once, hidden actions not in bindings, delete/empty final row no panic.
- **Gate:** B and `go test ./internal/tui/component -run PickList`.

**T-4.2 · Generic list and search · UX-05/07/08/09/10/16/20/21/25/26/28. Terra** — async paging, cache, filter and sort share one query identity.
- **Owned files:** S/list.go, C/filterbar.go, new S/list_query*.go. **Depends on:** R3.
- **Brief:** Use session fetcher, Table v2 and typed states; first page immediately visible with “100 of N” or “100 loaded”, load near end with one outstanding continuation, retry failed page without dropping rows, cancel on new search/unmount/Esc. Show updated age/refresh without blanking. Search bare text and ~alias; recognize valid operator syntax (including existing equality shorthand), report malformed expressions, live preview **loaded** rows only, Enter commits server query or honest local matching. Empty Backspace removes last chip; Tab suggests schema fields; scoped hints explain Esc blur/clear. Stable ID cursor across refresh, server sort if supported else typed “local, partial” until complete. Avoid resetting on every append. Preserve custom FlattenFunc/ListFunc, DetailViaList, pivot and picker paths (picker selection takes precedence; do not offer bulk/write keys there). Provide initialized query/picker constructors for dashboard/pins. Wire safe aliases, y/Y, ctrl+e, b save filter via pin store, fresh flash levels. Distinguish known integration 404, empty tenant and filtered empty; no “n creates” without verb+permission.
- **Acceptance:** fake paged backend proves one initial page, no request per keystroke, committed query versus preview, cancellation/stale reply, copy error/partial export scope visible, 80-column prompt and footer.
- **Gate:** B and `go test -race ./internal/tui/screen -run 'List|Filter|Picker|Sort|Page'`.

**T-4.3 · Detail and associations display · UX-02/05/09/10/12/14/19–21/24–26/28/29. Sonnet** — single-screen consumer of measured panes and modal.
- **Owned files:** S/detail.go and new S/detail_fields*.go. **Depends on:** R3.
- **Brief:** Use shared detail cache/age, retry/error/empty/loading, visible export and typed-delete modal. Show compact name/ID/status, user/device/group Identity/Status/Security/Attributes/Raw and generic ordered fallback. Wrap long/nested values under value origin; handle false vs missing, relative timestamps plus absolute with fake clock; expose raw without duplicating IDs or revealing masked fields. Underlined tabs with available counts; measure association body; name first, ID secondary, keep Enter drill-down, distinguish missing name from missing relationship. Define active bindings per tab (all fields only in Fields); y/Y, ctrl+e, D, e, b pin object; don't open edit from legacy export twice. Title/breadcrumb dedup for direct jumps; name feedback “Deleted user jdoe”.
- **Acceptance:** wide, narrow and scrolled user, device, group, unknown schema, no-name/long CJK ID; stale/404/readonly; a visible plan or chooser for every consumed modal key.
- **Gate:** B and `go test ./internal/tui/screen -run 'Detail|Assoc|Clipboard|Export'`.

**T-4.4 · Generic forms · UX-03/05/09/14/15/19/24/32. Sonnet** — isolated form flow on existing schema.
- **Owned files:** S/form.go and new S/form_validation*.go. **Depends on:** R3.
- **Brief:** Use session fetcher and measured focus window, singular “New user” / “Edit user jdoe”, human labels, persistent focused description, required-first groups, count+CLI path for skipped complex fields. Aggregate missing/invalid int/password/enum errors inline; revalidate on field exit/submit, focus first error. Tab/shift-tab/up/down navigate; j/k never navigate and remain literal in text, bool uses arrows/space; Enter on last and ctrl+s validate. Use the W3 leave veto for H, ctrl+o, quit/back and palette transitions (ctrl+c remains an interrupt). Track dirty changes, discard confirmation on Esc or navigation; valid submit generates changed-fields plan and only confirmed plan executes. Preserve MutateBodyFunc, omit unchanged/blank optional values as appropriate, password echo/confirmation and app immutability/verified update path.
- **Acceptance:** 80×24 all fields reachable, 3-problem count, bad ints+password mismatch together, read_only/dismiss/unchanged = zero writes, success names object, F1 works without losing typed '?'.
- **Gate:** B and `go test ./internal/tui/screen -run 'Form|Validation|Password|Discard'`.

**T-4.5 · Supported action adapters · UX-03/13/14/17/29. Terra** — command policy meets graph/command wire contracts.
- **Owned files:** new U/actions/*.go, internal/cmd/tui_actions.go, internal/cmd/{tui,graph,users,devices,commands}.go for thin adapters/extractions, new internal/graph/ and existing internal/command/ helpers as needed. **Depends on:** R3.
- **Brief:** Use the W1 session extension point so this compiles without edits in W4 screen worktrees. Register typed, allowlisted operations from cmd assembly against actual leaves/annotations; supply menu metadata, pure preview and execution against pinned clients/IDs. Share request building with existing CLI; don't run Cobra with mutated global flags in a tea.Cmd, parse command output, or shell-eval copied strings. Include users lock/unlock/reset-mfa/reset-password, device lock/restart/erase, commands run with explicit device/group target, graph bind/unbind with valid directions, delete and group-add for bulk. Reuse command.RunBody and graph resolver/validation, not an assumed generic DELETE/POST. Unknown or unsupported action unavailable, no CLI behavior change except classification already addressed. Honor plan token and user intent on every sink. For new v1 writes use existing verified paths/postcondition or show accepted/pending, never assert device execution from HTTP 200.
- **Acceptance:** contract tests compare actual paths/payloads/classes to CLI; never execute `commands run --plan` to build a preview. No provider installed = no advertised action.
- **Gate:** B and `go test ./internal/cmd ./internal/command ./internal/tui/actions`.

**T-4.6 · Home, registry destinations and pins · UX-05/09/10/11/18/19/24/28. Sonnet** — migrate the existing grid, preserve routing.
- **Owned files:** S/{home,submenu,home_fit_test,home_labels_test,registry_reachability_test}.go, U/{registry,custom_areas}.go, new S/destination*.go. **Depends on:** R3.
- **Brief:** Factor current openEntry switch into one typed destination resolver usable by Home, submenu and palette, including special screens and nested children; no second registry. Human/singular names, Title Case display labels, distinguish integration directory inventory vs Cloud Directories. Keep category order, two columns from 80/three when wide, ellipsize names, focused description, z collapse/expand, no ops counts or double title margin; text ro and submenu marker. Base labels on actual resource capability **and** role (not on GraphSourceType alone). Bind h/l, F2, b, /, enter only where active. Home Pinned row opens typed pins, preserve order, move/unpin via real actions; persistence failure reverts and flashes error. Support object/query navigation via stable registry keys and validated query data (use a destination value consumed on mount, not a dependency on a sibling's new constructor).
- **Acceptance:** legacy/new pins reopen correct query/object; pane focus/description never offscreen, directories and specialized routes reachable, no cross-org pins.
- **Gate:** B and `go test ./internal/tui/... -run 'Registry|Home|SubMenu|Bookmark|Pin'`.

**R4 · UX-02/03/05/07–21/24–29/31/32 · Sonnet** — independent workflow integration.
- **Owned files:** none. **Depends on:** T-4.1–4.6.
- **Brief:** Common R brief; compare legacy Home/list/detail/form/picker captures and navigate Home→filter→detail→edit→discard, reopen from pin; confirm display matches class/target and no clipboard false successes. Exercise client-side and server queries, stale reads and width cache.
- **Acceptance/gate:** R and `go test -race ./internal/tui/...`.

## Wave 5 — migrate independent screen families and add power actions

Each owner applies the screen migration checklist above **to every state** of the files named, including auxiliary detail screens in list files. Use before/after fixture comparisons; keep workflow-specific steppers/pagers, use PickList only for actual lists. Do not remove truncateTUI until all its callers migrate; keep a compatibility wrapper in the Apple owner's file around the tested cell-safe truncator. No sibling may rely on a new W5 symbol: features communicate through merged destination/session/binding interfaces; register specialized handlers on the owning screen, not in another team's hub file.

**T-5.1 · Apple MDM · UX-03/05/09/10/14/16/19/20/26/27/32. Sonnet** — mechanical policy/payload list and authoring migration.
- **Owned files:** S/apple_mdm_*.go. **Depends on:** R4.
- **Brief:** Migrate policies first then payload catalog to PickList/Table v2; replace byte truncation including show/form. Preserve selected template, builtin schema, multi-payload guard, editor and validation; preview/confirm both create and edit with shared modal, guard at final write; preserve form-local ctrl+e.
- **Acceptance:** 80-column lists, Unicode, readonly/no-create, cancel, offline schema/edited-policy round-trip and no-write-on-multi-payload guard.
- **Gate:** B and `go test ./internal/tui/screen -run 'Apple|Payload|MDM'`.

**T-5.2 · Windows MDM · UX-03/05/09/10/14/16/19/20/26/27/32. Sonnet** — mirrored policies/CSP and form patterns.
- **Owned files:** S/windows_mdm_*.go. **Depends on:** R4.
- **Brief:** Move custom policies then CSP catalog to PickList/Table v2, draft selection/loading/errors, CSP show, OMA-URI and registry forms to net layout/dynamic bindings/shared confirmation. Do not bundle Microsoft's catalog or test over network.
- **Acceptance:** checked-in synthetic catalog, long OMA paths, failed catalog retry, return from editor/picker to same draft; readonly offers no policy write; visible 80×24 plan and target.
- **Gate:** B and `go test ./internal/tui/screen -run 'Windows|CSP|OMA|Registry'`.

**T-5.3 · Bundles, recipes & workflows · UX-01/03/05/09/10/14/19/20/26/27/32. Sonnet** — migrate existing stage machines, not engines.
- **Owned files:** S/{bundle*,recipe*,workflow_authoring}.go and internal/cmd/tui_recipe_dispatch.go (W1 wiring seam). **Depends on:** R4.
- **Brief:** Use PickList for bundle/recipe rows, measured scroll bodies for plan/status/result/param/editor. Keep bundle.BuildApplyPlan and cleanup commands. Recipe “run” must display resolved steps, class, vars redacted and explicit confirm; local save-as-copy has its own prompt, plan-only never runs. Revalidate edited files, reject unsafe nested dispatch changing org/profile or invoking jc tui. Use an isolated, session-pinned dispatcher (e.g. exec current binary with argument vector, injected runner in tests); never reset process-global Viper keys concurrently with other TUI work. Hold a write lease for full run lifetime even if its screen leaves. Keep existing workflow role/approver picker callbacks, external editor and staged validation; no write on a background navigation.
- **Acceptance:** recipes with no params, invalid overrides, wrapped destructive step and covered/running screen, bundle partial failure, workflow review/cancel under read_only; zero premature fake dispatches.
- **Gate:** B and `go test -race ./internal/{recipe,tui/screen} -run 'Recipe|Bundle|Workflow'`.

**T-5.4 · Accurate, actionable dashboard · UX-04/05/08/09/10/19–23/26/32. Terra** — multi-source aggregation, retries and drill-down depend on query semantics.
- **Owned files:** S/{dashboard,dashboard_config,mfa_overview}.go, new S/dashboard_attention*.go. **Depends on:** R4.
- **Brief:** Plan requests per enabled widget, cheap verified counts where possible; stream/cap projected pages for measures that actually need records, share immutable results with list/MFA where query matches. Status mutually exclusive (locked/suspended/pending/active/unknown); use MFA overallStatus, not TOTP alone. Label first min(5,N) policy sample of known N (unknown N explicit). Keep prior values and updated times while refreshing/errors; loading, failed, partial and real zero distinct incl. Events by Service. One epoch per refresh, one scheduled timer; stop/pause hidden auto-refresh, cap retries/concurrency. Show org/region via header. Focus reachable enabled widget/bar, Enter opens the same scoped query/sample (suspended, devices offline >7d sorted by lastContact, failed policy statuses). Add Attention for locked, offline >30d, failed policies, active alerts, expiring passwords; use existing verified fields/aggregations or “unavailable” with cause rather than speculative counts; only show drill-in when backed by data. Respect missing/invalid dates and current settings.
- **Acceptance:** generated fixture counts reconcile Overview, disabled widgets not fetched, no reset-to-zero on refresh, stale retry ignored, focus+Enter lands on expected filter/sort/scope, settings reachable via new key.
- **Gate:** B and `go test -race ./internal/tui/screen -run 'Dashboard|MFA|Attention'`.

**T-5.5 · Bulk list operations · UX-03/10/14/17/25. Terra** — aggregated authorization and asynchronous partial failures.
- **Owned files:** S/list.go and new S/list_bulk*.go. **Depends on:** R4.
- **Brief:** Space marks ID, V selects anchored visible range, focus marker independent of mark; count in header, clear on query/tenant change or reconcile explicitly, never implicitly select unloaded matches. Selected rows drive delete, supported suspend/lock, group add via AsPicker, copy newline IDs, export only selection. Show ordered, frozen IDs/targets/profile in one aggregate plan; validate all before executing, require explicit batch force-equivalent confirmation (typed for destructive), no global --force bypass. No automatic re-execution after partial failure: record per-row success/error with original index, refresh touched resources; retry failed subset needs a new plan.
- **Acceptance:** paging/reorder after preview can't change targets; mixed success, cancel/readonly, read-only copy/export and picker (no marking) tests.
- **Gate:** B and `go test -race ./internal/tui/screen -run 'Bulk|Mark|Batch|Picker'`.

**T-5.6 · Detail action menu, relations & event jump · UX-03/10/12–14/29/33. Sonnet** — bind verified adapters to one screen.
- **Owned files:** S/detail.go, new S/detail_actions*.go. **Depends on:** R4.
- **Brief:** A opens only installed allowed actions with target, actual jc:class and destructive text/color marker; . alias optional if working. Offer user/device/command verbs, select command target, a on associations opens AsPicker, D explicitly unbinds selected target; never fall through to whole-object delete. Lazy parallel tab counts (small concurrency cap, per-source cache, unknown until known, reuse traversal for rows); keep names first, preserve IDs and drill-down on failed name resolution. Invalidate both ends after confirm. i on user/device emits a scoped Insights destination with the **correct** username/system ID (never empty/unfiltered).
- **Acceptance:** fake menu/picker/plan/write/back, patch missing name, wrong target/type, old generation, readonly and modal keys with exact number of requests.
- **Gate:** B and `go test ./internal/tui/screen -run 'Detail|Association|Action|Picker'`.

**T-5.7 · Insights and Event Detail · UX-05/09/10/16/20/21/25/26/32/33. Sonnet** — isolated query/result screen using owned timers.
- **Owned files:** S/{insights_form,event_detail}.go and new S/insights_follow*.go. **Depends on:** R4.
- **Brief:** Consume typed Insights destination incl. object scope and service/time preset. Use shared fetcher and api.InsightsQuery.SearchTermFilter (proper wire encoding); prefill/show scope, allow known-event suggestions and free text, retain presets plus validated custom time. f toggles follow in results: poll no faster than 10s, one outstanding query, overlap/dedupe by stable event ID, bounded history, highlight new rows textually and preserve focused row. Backoff 429, cancel/pause on leave/cover, resume once; don't reuse stale generation or pretend a capped page is complete. Test scoped fixture results, avoid unfiltered fallback. Event detail: x explain unchanged, y JSON, ctrl+e export, typed errors/age, bounded modal; existing AI redaction/sanitization not weakened.
- **Acceptance:** fake clock repeated pages, 429 and exit, F1 from focused field, same user/device scope on every poll, native/OSC52 failure; no live Insights/LLM calls.
- **Gate:** B and `go test -race ./internal/tui/screen -run 'Insights|EventDetail|Follow'`.

**T-5.8 · Remaining settings & domain browsers · UX-03/05/09/10/14/16/19/20/26/27/32. Sonnet** — bounded family of migrations.
- **Owned files:** S/{device_settings,password_policy,directories_list,patch_policies_list,table_picker}.go. **Depends on:** R4.
- **Brief:** Use PickList for directories, grouped patch policies and System Insights table names (including filter j/k as letters); keep nested detail/policy bodies as measured pagers. Move device settings and password policy to verified, org-scoped diff→confirm (full settings read/merge; don't write first visible MSP org); preserve unknown fields. Convert hints and states in every embedded screen, including unavailable/permission and no selection.
- **Acceptance:** grouped focus across header at bottom, directory health unknown vs empty, unconfigured 404 named, read_only local navigation but no setting write, both editor submit/cancel and long-body scroll.
- **Gate:** B and `go test ./internal/tui/screen -run 'Settings|PasswordPolicy|Director|Patch|TablePicker'`.

**T-5.9 · Command palette · UX-04/09/11/18/24/28. Terra** — search, recents and modal navigation span registries and session routing.
- **Owned files:** U/{app,palette}.go, C/palette*.go, S/destination*.go, internal/cmd/tui.go. **Depends on:** R4.
- **Brief:** Install :/ctrl+k outside text/confirm, reuse Home resolver and small ranked subsequence scorer for registry paths incl. SubMenu children, actions (dashboard, profile switch if installed, SSO last 24h), session-scoped last 10 distinct destinations and typed pins. @term and resource-qualified object search use actual V1 endpoints/fields with debounce/cancel/bounds; ambiguous matches require selection, then direct detail by stable ID. No shell commands or automatic mutations; action launches existing plan path. Esc restores focus, no '? help' claim while editing unless that key opens help. Expose overlay/terminal hooks for switcher without creating package cycles.
- **Acceptance:** 'grp', 'google', @alice and 'user alice', slow A after faster B, empty/error/readonly, cross-resource and back from direct detail, long results at 80×24.
- **Gate:** B and `go test -race ./internal/tui/... -run 'Palette|Destination|Recent'`.

**R5 · UX-01–06/08–14/16–33 · Sonnet** — broad migration regression pass.
- **Owned files:** none. **Depends on:** T-5.1–5.9.
- **Brief:** Common R brief on all screen families; check each old constructor/registry route, remaining raw hint strings, every direct mutation, glyph and whole-frame measurements. Verify bulk vs single delete vs unbind vs picker; drill from partial dashboard, confirm Insights scope and old-org recents not displayed.
- **Acceptance/gate:** R and `go test -race ./internal/tui/... && make lint`.

## Wave 6 — switch safely, then integrate with the terminal

**T-6.1 · Profile switch & session lifecycle · UX-01/03/04/09/11/21/24/28/30. Terra** — concurrent reads, recipe dispatch and profile overrides make this more than a config picker.
- **Owned files:** internal/cmd/{tui,tui_session}.go, U/{app,nav,session,routing}.go, U/session/*, new S/profile_switch*.go, internal/config/tui_profile*.go. **Depends on:** R5.
- **Brief:** Install P/palette action only in safe browse modes; preview effective profile/org/region/role and any credential/host override. Switch **for this TUI session**, not the user's persistent default. Use existing profile/auth/region precedence (all four host families); for pinned --org/JC_PROFILE or overriding key/org/host settings that prevent unambiguous attribution, disable switch with a reason rather than relabeling the old client. Reject nonexistent profile/ambiguous org for writes. Keep selection cancelable up to commit. Drain before changing global config: refuse while a write, external editor, bulk or non-cancellable recipe holds a lease, even off-stack; stop new work, cancel and join tracked reads/timers/dispatchers or refuse if they cannot quiesce. Ensure even domain clients, custom lists, recipe subprocesses and refreshers have stopped reading global configuration before switching. A closed model is not proof its goroutine stopped. Prefer reassembly at a session boundary in cmd (fresh Home/App/deps); no live Viper mutation in another goroutine. Restore prior override on failed construction/exit. Epoch-scope direct program sends, plans, cache writes, flashes and timers. Drop stack/selection, transient recents, old caches and resolver/client handles, reload only new scoped pins, re-fetch header before treating identity as verified. Wire the terminal adapter via the previously published hooks; merge doesn't require editing another W6 owner's files.
- **Acceptance:** A→B identical IDs, delayed old fetch/tick/delete/recipe completion, RO→RW and reverse, ambiguous MSP, override, failed credential lookup, cancel mid-switch: no old rows under B, no B request from an A plan.
- **Gate:** B and `go test -race ./internal/{cmd,config,tui/...}`.

**T-6.2 · Terminal integration · UX-05/09/16/27/31/32. Sonnet** — thin platform/coordinate adaptations.
- **Owned files:** new U/terminal*.go and internal/cmd/tui_terminal*.go, S/{list,home}.go, C/{table,picklist}.go for row/scroll adapters, internal/config/config.go for recognized tui.mouse/tui.plain settings. **Depends on:** R5.
- **Brief:** Use existing cmd program-option hook for opt-in tui.mouse=true → WithMouseCellMotion; wire Tea window title (jc · profile · sanitized current screen) on mount/nav/switch, ctrl+z via tea.Suspend on supported platforms, restore/redraw on resume. Scroll wheel and single-click selection use content coords after header, table headers and visible offset; ignore hits on chrome/disabled rows, modal owns its hits. Never click-confirm or click-run destructive actions. Default terminal text selection remains unchanged. Expose pure option/command builders to test without changing the test terminal; no-op unsupported terminal integrations without advertising them.
- **Acceptance:** off/on wheel and hit tests for scrolled list and picker, title injection stripped, resume retains draft, plain mode excludes spinners.
- **Gate:** B and `go test ./internal/cmd ./internal/config ./internal/tui/... -run 'TUI|Terminal|Mouse|Title|Suspend'`.

**T-6.3 · Binding & reachability audit · UX-03/05/09/10/14/19/27/30/32. Sonnet** — final pattern and negative tests independent of new terminal/session wiring.
- **Owned files:** new S/uxbindings_test.go, U/uxcontract_test.go, S/uxreach_test.go; no production fixes. **Depends on:** R5.
- **Brief:** Enumerate Home/registry destinations including submenus, command palette, all nested and virtual screen modes. Build an implementation/fixture manifest so adding a new reachable concrete screen without bindings/test coverage fails. Compare actual short/full help to enabled handlers; press advertised keys with reset fixtures and assert intended navigation, state change or recorded action (including modal remaps), not merely presence in a map. Negative cases for empty/readonly/picker/modal/busy/text, old destructive key and no default phantom actions. Detect remaining hand-written “Esc back” footers/rogue hex and direct unguarded write dispatches; return a precise fix list to responsible owners.
- **Acceptance:** intentionally disabling a handler fails the test for its advertised key, both monochrome and color cases exercised.
- **Gate:** `go test -count=1 ./internal/tui/... -run 'UXBindings|UXReach|UXContract'`.

**R6 · UX-01/03–05/09–11/14/16/19/21/24/27/28/30–32 · Sonnet** — independent tenant isolation and keyboard/mouse QA.
- **Owned files:** none. **Depends on:** T-6.1–6.3.
- **Brief:** Common R brief; run A/B fake transport tests under race detector with a held writer, pending user lookup and open confirm, prove correct headers/destinations. Repeat with mouse off/on, title/suspend/resume via fake terminal. No orphaned workers or stale hints.
- **Acceptance/gate:** R and `go test -race ./internal/{cmd,config,tui/...}`.

## Wave 7 — integrate and publish

**T-7.1 · Integration, golden suite and release notes · UX-01–33. Sonnet** — test/docs consolidation after architectural gates, not a new architecture pass.
- **Owned files:** U/uxintegration_test.go, S/uxfixture_test.go, S/testdata/ux-final/, U/{app,nav,app_test}.go and former provider files solely for deleting unused adapters, README.md, AGENTS.md, new CHANGELOG.md (Unreleased), docs/solutions/design-patterns/tui-session-layout-and-bindings-2026-12-10.md, go.mod/go.sum if directness changed; docs/site/ generated outputs only if catalog differs. **Depends on:** R6.
- **Brief:** Remove StandardKeysProvider/HelpProvider, old string methods/tests/static help, remaining compatibility shims with zero callers; fail a source check on legacy providers or production per-screen NewFetcher(). Verify session installed on every path; no unguarded writes or dimension reserves. Add table-driven **App.View** fit and focused-row/target assertions over every registered destination (including children) and nested screen fixture; per-state representative golden text at 80×24, 100×30, 200×50, mono/light/dark/ASCII; tiny/unknown initial size then resize, long/no-org header, all-fields, failed API, two stacked lists, pinned query, typed-delete and mixed bulk results. Use deterministic clocks/widths; assert lipgloss.Height <= h and every line's ANSI-aware cell width <= w, plus semantic visibility (clipping all content is not a pass). Golden updates by deliberate review only.

Document keys **old → new**, conflicting e semantics and one-release alias expiration, F1 in text, event x, profile session/overrides, role enforcement, mouse/plain and pins/backwards read in README + CHANGELOG Unreleased; include launcher classification/impact on multi, bookmark migration/rollback instructions. AGENTS.md describes screen registration, net sizes, enabled bindings, mounted message routing and authorization. Solutions entry per docs/solutions/README.md: YAML title matching H1, date of decision, category: design-patterns, module: internal/tui, tags, applies_when list; Context/Guidance/Alternatives with reasons not to broadcast all messages or duplicate key strings. No tracked CHANGELOG at baseline; mirror migration note in release PR body (release labels generate published notes).
- **Acceptance/gate:** B, `go test ./... && go test -race ./internal/tui/... && make fmt-check lint verify-site`, `go test ./docs/solutions ./internal/cmd -run 'Frontmatter|Class|TUI'`. If site catalog changes, regenerate with make site then recheck; do **not** refresh OpenAPI artifacts for a TUI change. Only if spec-derived outputs changed, run **make verify-generated** in network-enabled spec CI, not tenant tests. With full tags/history and authenticated gh on release/main, run **bash scripts/unreleased-check.sh** (checks uncovered release-labelled merges, **not** markdown); otherwise record “not applicable on feature branch” with release owner follow-up.

**R7 · UX-01–33 · Sonnet** — independent final go/no-go, not the golden author.
- **Owned files:** none. **Depends on:** T-7.1.
- **Brief:** Common R brief on full branch against baseline; inspect goldens visually at all three sizes (esp. name typed before delete), exercise read_only→switch, multi-select→plan→cancel, Help during load, CLI key migration, and verify docs plus every coverage row.
- **Acceptance/gate:** R, `go build ./... && go test -count=1 ./... && make lint verify-site` and applicable release checks above; no residual baseline exceptions. Report outstanding terminal/platform limitations explicitly. No release until all blockers resolved.

## Coverage matrix (implementation owners, independent of R tasks)

| UX | Deliverable | Tasks |
|---|---|---|
| UX-01 | Owned async completion & timers | T-1.1, T-5.3, T-6.1 |
| UX-02 | Visible delete/export | T-2.1, T-3.2, T-4.3 |
| UX-03 | Role enforced at every tenant write | T-1.2, T-2.1, T-4.5, T-5.1–5.3, T-5.5–5.6, T-5.8, T-6.1 |
| UX-04 | Verified org header & safe switch | T-1.2, T-2.2, T-6.1 |
| UX-05 | Content budgets; focus and fit | T-1.3, T-2.2, T-3.1, T-4.1–4.4, T-4.6, T-5.1–5.4, T-5.7–5.8, T-7.1 |
| UX-06 | Adaptive palette, mono selection | T-2.3, T-3.1, T-3.3 |
| UX-07 | Live search, chips & completion | T-4.1, T-4.2 |
| UX-08 | Progressive paging, cheap counts | T-2.4, T-4.2, T-5.4 |
| UX-09 | Binding-driven contextual help | T-3.1, T-4.1–4.4, T-4.6, T-5.1–5.4, T-5.7–5.9, T-6.3, T-7.1 |
| UX-10 | Consistent remaps & aliases | T-3.1, T-4.2–4.3, T-4.6, T-5.1–5.8, T-6.3, T-7.1 |
| UX-11 | Fuzzy jump & search | T-4.6, T-5.9 |
| UX-12 | Resource detail hierarchy | T-4.3 |
| UX-13 | Classified actions, graph writes | T-1.2, T-3.2, T-4.5, T-5.6 |
| UX-14 | Mandatory plan/confirm & feedback | T-2.1–2.2, T-3.2, T-4.3–4.5, T-5.1–5.3, T-5.5–5.6, T-5.8 |
| UX-15 | Validated, scrollable forms | T-3.2, T-4.4 |
| UX-16 | Table v2, typed sort, domain tables | T-3.3, T-4.1–4.2, T-5.1–5.2 |
| UX-17 | Mark, range and batch | T-3.2–3.3, T-4.5, T-5.5 |
| UX-18 | Focused Home grid | T-4.6 |
| UX-19 | Hierarchy, hints, semantic tokens | T-2.3, T-3.3, T-4.3–4.4, T-4.6, T-5.1–5.4, T-5.8 |
| UX-20 | Honest, actionable errors | T-2.4–2.5, T-4.2–4.3, T-5.4, T-5.7–5.8 |
| UX-21 | Session cache & invalidation | T-1.2, T-2.4, T-4.2–4.4, T-5.4, T-5.7, T-6.1 |
| UX-22 | Dashboard accuracy & freshness | T-5.4 |
| UX-23 | Dashboard attention & drill-down | T-5.4 |
| UX-24 | Typed, shortened trail & back/home | T-2.2, T-3.1, T-4.3–4.4, T-5.9 |
| UX-25 | Clipboard, export path, CLI equivalent | T-3.4, T-4.2–4.3, T-5.5, T-5.7 |
| UX-26 | Loading, empty, cancellation | T-2.4–2.5, T-3.3, T-4.1–4.3, T-5.1–5.4, T-5.7–5.8 |
| UX-27 | PickList + individual migrations | T-3.3, T-4.1, T-5.1–5.3, T-5.8 |
| UX-28 | Migrated pins, object/query bookmarks | T-3.5, T-4.2–4.3, T-4.6, T-5.9, T-6.1 |
| UX-29 | Traversal, names/counts, scoped bind/unbind | T-2.4, T-4.3, T-4.5, T-5.6 |
| UX-30 | Scoped header/footer & toasts | T-2.2, T-3.1, T-6.3 |
| UX-31 | Title, opt-in mouse, suspend | T-3.3, T-4.1, T-6.2 |
| UX-32 | ASCII glyphs, plain static rendering | T-2.3, T-3.1, T-3.3, T-4.4, T-5.1–5.4, T-5.7–5.8, T-7.1 |
| UX-33 | Scoped Insights, suggestions & follow | T-2.4, T-5.6, T-5.7 |

## Rollback / release discipline

- Record the reviewed tip and fixture results at each barrier. Revert a bad screen migration alone while its adapter still exists; otherwise roll back in **reverse DAG order** to the last green tip. Don't mix an old screen expecting full terminal height or old export keys with the new dispatcher without its matching adapter.
- For suspected cross-profile writes, stale plans or wrong graph targets: disable the affected action registration/switch immediately (hints disappear with it); default deny, retain read-only enforcement. Never “roll back” by restoring unguarded direct mutation or replaying partial bulk work. Report completed IDs and CLI remediation; there is no automatic undo of JumpCloud changes.
- Cache or paging regression: turn off background refresh/prefetch, fall back to explicit bounded paging/refresh with incomplete counts labeled. Rate limits pause polls; never replace errors with zeros. If switch cannot drain, keep current identity and tell operator to relaunch with --org; don't clear the header first.
- Config/pins: preserve/migrate data non-destructively; back up config before any write-format change, restore only that section on downgrade. Key rollout: ship old→new table with the release, remove safe legacy aliases **after one release**, never restore an ambiguous/destructive shortcut. Keep plain keyboard-only operation viable if mouse/OSC52 unsupported.
