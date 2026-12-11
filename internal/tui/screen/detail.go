package screen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/transrule"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/TheJumpCloud/jc-cli/internal/workflow"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
)

// DetailScreen shows one resource: a compact header, the Fields tab and, for
// graph resources, the Associations tab. Rendering lives in
// detail_fields_view.go and the field model in detail_fields.go.
type DetailScreen struct {
	entry tui.ResourceEntry
	id    string
	name  string
	data  json.RawMessage

	viewport viewport.Model
	spinner  spinner.Model
	frame    int // spinner frame for the Loading component
	fetcher  *fetch.Fetcher
	now      func() time.Time // injected clock: relative times and ages

	generation  int64
	loading     bool // first read in flight, nothing to show yet
	refreshing  bool // revalidating data that is already shown
	loadErr     error
	staleErr    error // a refresh failed; the data shown is older
	loadCancel  context.CancelFunc
	loadStarted time.Time
	fetchedAt   time.Time
	extraFields int // fields "all fields" would add; it is offered only if > 0
	allFields   bool
	direct      bool   // reached without its list on the trail: the title names the type
	err         string // last action error (a failed delete or action), shown as a banner
	errWhat     string // what failed; empty means "Delete failed"

	width  int
	height int
	ready  bool

	exporting  bool
	deleting   bool // a delete is in flight
	deleted    bool // the delete landed; this screen is about to pop
	confirming bool // the delete plan is open
	deleteGen  int64
	session    *session.Session
	confirm    *component.Confirm
	pending    tea.Cmd // command produced by the confirmation callback
	ran        bool    // the callback ran during the current confirmKey

	// Actions (detail_actions.go).
	chooser        *component.PickList[actionChoice]
	actPick        *actionPick
	actPreviewing  bool // an action's review (reads only) is in flight
	actRunning     bool // an action's writes are in flight
	actGen         int64
	actCancel      context.CancelFunc
	actLabel       string
	confirmCaption string // the heading above the open plan
	confirmVerb    string // what y does, for the footer

	// Associations tab state.
	activeTab      int // 0=fields, 1=associations
	assocTargets   []string
	assocTargetIdx int
	assocData      map[string][]json.RawMessage
	assocLoading   bool
	assocErr       string
	assocErrV      error
	assocTable     component.Table
	assocGen       int64
	assocNames     map[string]string // id → resolved name (shared across target types)
	namesPending   bool              // a name lookup for the current rows is in flight
}

// detailLoadMsg is the result of a cached detail read.
type detailLoadMsg struct {
	Generation int64
	Result     fetch.PageResult
	Err        error
}

// Seams for pins; tests replace them.
var (
	detailPinsLoad = config.LoadPins
	detailPinsSave = config.SavePins
)

func (d *DetailScreen) SetSession(s *session.Session) {
	d.session = s
	d.dropConfirm()
	d.closeActions()
}

// NewDetailScreen creates a detail screen for a specific resource.
func NewDetailScreen(entry tui.ResourceEntry, id, name string) *DetailScreen {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = style.Spinner

	var targets []string
	if entry.GraphSourceType != "" {
		targets = tui.ValidAssocTargets[entry.GraphSourceType]
	}

	d := &DetailScreen{
		entry:        entry,
		id:           id,
		name:         name,
		spinner:      s,
		viewport:     viewport.New(0, 0),
		fetcher:      fetch.NewFetcher(),
		now:          time.Now,
		assocTargets: targets,
		assocData:    make(map[string][]json.RawMessage),
		assocNames:   make(map[string]string),
	}
	d.assocTable.Specs = d.assocSpecs()
	return d
}

// SetFetcher allows injecting a custom fetcher (for tests).
func (d *DetailScreen) SetFetcher(f *fetch.Fetcher) {
	d.fetcher = f
}

// SetDirect marks a detail reached without its list beneath it (pins, pivots,
// association drill-down): its trail entry then names the type, so the
// breadcrumb is not just a bare name. List-opened details leave it unset, as
// the list already supplies the type.
func (d *DetailScreen) SetDirect() { d.direct = true }

func (d *DetailScreen) kind() string { return singular(d.entry.DisplayName, d.entry.Key) }

// Title is the trail entry: the object's name (or its ID when unnamed).
func (d *DetailScreen) Title() string {
	t := safe(d.name)
	if t == "" {
		t = safe(d.id)
	}
	if d.direct {
		return d.kind() + ": " + t
	}
	return t
}

func (d *DetailScreen) Init() tea.Cmd {
	return tea.Batch(d.spinner.Tick, d.loadDetail(false))
}

// readCmd is the uncached read of this object, or nil when it has no endpoint.
func (d *DetailScreen) readCmd() tea.Cmd {
	e, f, id := d.entry, d.fetcher, d.id
	if e.ListFunc != nil {
		return f.FetchCustomDetail(e.Key, fetch.CustomListFunc(e.ListFunc),
			func(r json.RawMessage) string { return tui.RowID(r, e.Schema.IDField) }, id, 0)
	}
	switch e.ClientType {
	case tui.ClientV1:
		return f.FetchV1Detail(e.Key, e.ListEndpoint, id, 0)
	case tui.ClientV2:
		if e.DetailViaList {
			// Resources with no single-get endpoint (e.g. /applemdms).
			return f.FetchV2DetailViaList(e.Key, e.ListEndpoint, id, 0)
		}
		return f.FetchV2Detail(e.Key, e.ListEndpoint, id, 0)
	}
	return nil
}

// loadDetail reads through the session's shared detail cache: a fresh hit is
// shown at once, a stale hit is shown while it revalidates, and refresh (r)
// bypasses the cache. Data already on screen is never blanked by a reload.
func (d *DetailScreen) loadDetail(refresh bool) tea.Cmd {
	if d.loadCancel != nil {
		d.loadCancel()
	}
	d.generation = fetch.NextGeneration()
	gen := d.generation
	d.loadErr, d.staleErr = nil, nil
	read := d.readCmd()
	if read == nil {
		d.loading, d.refreshing = false, false
		d.loadErr = fmt.Errorf("%s has no read endpoint", d.entry.Key)
		return nil
	}
	d.loadStarted = d.now()
	ctx, cancel := context.WithCancel(context.Background())
	pk := fetch.PageKey{Kind: "detail", Resource: d.entry.Key, Query: d.id}
	cached, run, cancelRun := d.fetcher.PageRequest(ctx, pk, gen, fetch.DetailTTL, 20*time.Second, refresh,
		func(context.Context) (fetch.PageResult, error) {
			m, _ := read().(fetch.DetailResultMsg)
			if m.Err != nil {
				return fetch.PageResult{}, m.Err
			}
			return fetch.PageResult{Rows: []json.RawMessage{m.Data}, Complete: true}, nil
		})
	d.loadCancel = func() {
		cancel()
		if cancelRun != nil {
			cancelRun()
		}
	}
	d.loading, d.refreshing = d.data == nil, d.data != nil
	if cached != nil && len(cached.Rows) > 0 {
		d.applyDetail(cached.Rows[0], cached.FetchedAt)
		d.loading, d.refreshing = false, run != nil
	}
	if run == nil {
		d.refreshing = false
		return nil
	}
	return tea.Batch(d.spinner.Tick, func() tea.Msg {
		r, err := run()
		return detailLoadMsg{Generation: gen, Result: r, Err: err}
	})
}

func (d *DetailScreen) applyDetail(data json.RawMessage, at time.Time) {
	d.data, d.fetchedAt = data, at
	d.loadErr, d.staleErr = nil, nil
	// The list's name wins: its name field can differ from the schema's.
	if f := d.entry.Schema.NameField; f != "" && d.name == "" {
		d.name = component.ExtractName(data, f)
	}
	_, d.extraFields, _ = buildFields(d.entry.Key, d.entry.Schema, d.id, data, false, d.now())
}

// loadDone records a finished read. A failure with data on screen keeps the
// data and marks it stale; with nothing to show it becomes the error state.
func (d *DetailScreen) loadDone(data json.RawMessage, at time.Time, err error) {
	d.loading, d.refreshing = false, false
	switch {
	case err == nil:
		d.applyDetail(data, at)
	case d.data != nil:
		d.staleErr = err
	default:
		d.loadErr = err
	}
}

func (d *DetailScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		d.width, d.height, d.ready = msg.Width, msg.Height, true
		return d, nil

	case detailLoadMsg:
		if msg.Generation != d.generation {
			return d, nil
		}
		var row json.RawMessage
		err := msg.Err
		if err == nil {
			if len(msg.Result.Rows) == 0 {
				err = errors.New("empty response")
			} else {
				row = msg.Result.Rows[0]
			}
		}
		d.loadDone(row, msg.Result.FetchedAt, err)
		return d, nil

	case fetch.DetailResultMsg:
		if msg.Generation != d.generation {
			return d, nil
		}
		d.loadDone(msg.Data, d.now(), msg.Err)
		return d, nil

	case tui.RefreshListMsg:
		// A write elsewhere (the edit form) changed this object.
		if d.data == nil || d.inflight() || d.deleted {
			return d, nil
		}
		return d, d.loadDetail(true)

	case spinner.TickMsg:
		if d.loading || d.refreshing || d.assocLoading || d.actBusy() {
			var cmd tea.Cmd
			d.spinner, cmd = d.spinner.Update(msg)
			d.frame++
			return d, cmd
		}
		return d, nil

	case fetch.AssociationsResultMsg:
		if msg.Generation != d.assocGen {
			return d, nil
		}
		d.assocLoading = false
		if msg.Err != nil {
			d.assocErrV = msg.Err
			d.assocErr = msg.Err.Error()
			return d, nil
		}
		d.assocData[msg.TargetType] = msg.Data
		d.assocTable.Rows = msg.Data
		d.assocTable.Cursor = 0
		d.assocTable.Offset = 0
		cmd := d.resolveAssocNames()
		d.namesPending = cmd != nil
		d.enrichAssocRows()
		return d, cmd

	case fetch.AssocNamesResolvedMsg:
		if msg.Generation != d.assocGen {
			return d, nil
		}
		for id, name := range msg.Names {
			d.assocNames[id] = name
		}
		d.namesPending = false
		d.enrichAssocRows()
		return d, nil

	case detailOpenActionsMsg:
		if msg.id != d.id {
			return d, nil
		}
		return d, d.openChooser()

	case detailRefreshLinksMsg:
		delete(d.assocData, msg.target)
		if d.activeTab != 1 || len(d.assocTargets) == 0 || d.assocTargets[d.assocTargetIdx] != msg.target {
			return d, nil
		}
		return d, d.fetchAssoc()

	case detailActionPreviewMsg:
		if msg.gen != d.actGen {
			if msg.plan != nil {
				msg.plan.Invalidate() // a review nobody can confirm any more
			}
			return d, nil
		}
		return d, d.actionPreviewed(msg)

	case detailActionResultMsg:
		if msg.gen != d.actGen {
			return d, nil
		}
		return d, d.actionDone(msg)

	case fetch.MutationResultMsg:
		if msg.Generation != d.deleteGen {
			return d, nil
		}
		d.dropConfirm()
		d.deleting = false
		if msg.Err != nil {
			d.errWhat, d.err = "", msg.Err.Error()
			return d, nil
		}
		d.deleted = true
		text := "Deleted " + strings.ToLower(d.kind()) + " " + safe(d.deleteLabel())
		return d, tea.Batch(
			func() tea.Msg { return tui.FlashMsg{Text: text, Severity: component.Success} },
			func() tea.Msg { return tui.PopScreenMsg{} },
			func() tea.Msg { return tui.RefreshListMsg{} },
		)

	case tea.KeyMsg:
		if cmd, ok := tui.BindingMap(d.Bindings()).Dispatch(msg); ok {
			return d, cmd
		}
		switch {
		case d.chooser != nil:
			return d, nil // the chooser owns every key; its bindings handled the ones it uses
		case d.exporting:
			d.exporting = false // any other key cancels the format prompt
			return d, nil
		case d.confirming:
			return d, d.confirmKey(msg)
		case d.activeTab == 1:
			return d, d.handleAssocKeys(msg)
		}
		return d, d.scrollFields(msg)
	}

	return d, nil
}

func (d *DetailScreen) scrollFields(msg tea.KeyMsg) tea.Cmd {
	switch {
	case key.Matches(msg, tui.NavKeyMap.Top):
		d.viewport.GotoTop()
		return nil
	case key.Matches(msg, tui.NavKeyMap.Bottom):
		d.viewport.GotoBottom()
		return nil
	}
	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return cmd
}

// Dispose cancels an in-flight read and closes any open plan.
func (d *DetailScreen) Dispose() {
	if d.loadCancel != nil {
		d.loadCancel()
	}
	d.dropConfirm()
	d.closeActions()
	if d.actCancel != nil {
		d.actCancel()
	}
}

func (d *DetailScreen) dropConfirm() {
	if d.confirm != nil {
		d.confirm.Invalidate()
	}
	d.confirm, d.confirming, d.pending = nil, false, nil
}

func (d *DetailScreen) deleteLabel() string {
	if d.name != "" {
		return d.name
	}
	return d.id
}

// deletePhrase is the exact text the operator types: the name as displayed
// (sanitized, whitespace collapsed), or the ID for an unnamed object.
func (d *DetailScreen) deletePhrase() string {
	if p := strings.Join(strings.Fields(safe(d.deleteLabel())), " "); p != "" {
		return p
	}
	return safe(d.id)
}

// beginDelete opens the delete plan. It is the only way to start a delete and
// every refusal explains itself. The plan is bound to this object's ID: a
// confirmation after the screen points elsewhere writes nothing.
func (d *DetailScreen) beginDelete() tea.Cmd {
	if d.data == nil || !hasVerb(d.entry.Schema.Verbs, "delete") || d.inflight() || d.actPreviewing {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"operation": "delete", "id": d.id})
	if !writable(d.session) {
		return writeBlockedFlash(d.session, "")
	}
	if !registryWriteAvailable(d.session, d.entry, "delete") {
		return writeBlockedFlash(d.session, "no authorizable CLI path for delete")
	}
	a := session.NewAction(d.entry.WritePath("delete"), []string{d.id}, payload)
	if err := d.session.Check(a); err != nil {
		return d.writeBlocked(err)
	}
	// before is only the ID: the object itself is not part of the diff, so
	// nothing in it (masked or not) can reach the plan.
	before, _ := json.Marshal(map[string]string{"id": d.id})
	plan := session.NewPlan(d.session, a, before, d.deletePhrase())
	d.confirm = component.NewConfirm(d.session, plan, d.runDelete)
	d.confirmCaption = fmt.Sprintf("Delete \"%s\" (%s)", safe(d.deleteLabel()), strings.ToLower(d.kind()))
	d.confirmVerb = "delete"
	d.confirm.SetSize(max(d.width, 80), max(d.height-4, 12))
	d.confirming = true
	return nil
}

// confirmKey hands a key to the open plan and collects what it started.
func (d *DetailScreen) confirmKey(msg tea.KeyMsg) tea.Cmd {
	if d.confirm == nil {
		d.confirming = false
		return nil
	}
	d.ran = false
	d.confirm.Update(msg)
	d.confirming = d.confirm.Confirming()
	if !d.confirming {
		d.confirm = nil
	}
	cmd := d.pending
	d.pending = nil
	// The plan closed on y without running: its authorization failed. Say so.
	if !d.confirming && !d.ran && msg.String() == "y" {
		return d.writeBlocked(errors.New("the reviewed plan could not be authorized"))
	}
	return cmd
}

// runDelete is the confirmation callback, run only after the plan was
// authorized for the exact reviewed action.
func (d *DetailScreen) runDelete(a session.Action) {
	d.ran = true
	// The reviewed target is authoritative: refuse if the screen now points elsewhere.
	if len(a.Targets) != 1 || a.Targets[0] != d.id {
		d.pending = d.writeBlocked(fmt.Errorf("delete target changed after review; press D to plan again"))
		return
	}
	auth, err := d.session.Authorize(a)
	if err != nil {
		d.pending = d.writeBlocked(err)
		return
	}
	gen := fetch.NextGeneration()
	s := d.session
	guard := func() error { return auth.Consume(s, a) }
	var cmd tea.Cmd
	switch d.entry.ClientType {
	case tui.ClientV1:
		cmd = d.fetcher.DeleteV1(d.entry.Key, d.entry.ListEndpoint, a.Targets[0], gen, guard)
	case tui.ClientV2:
		cmd = d.fetcher.DeleteV2(d.entry.Key, d.entry.ListEndpoint, a.Targets[0], gen, guard)
	}
	if cmd == nil {
		d.pending = d.writeBlocked(errors.New("this resource has no delete endpoint"))
		return
	}
	d.deleteGen, d.deleting, d.err = gen, true, ""
	d.pending = cmd
}

// typing reports that the open plan still wants the typed name (and so owns
// every printable key).
func (d *DetailScreen) typing() bool {
	return d.confirming && d.confirm != nil && d.confirm.Phase() == component.PhaseTyping
}

func (d *DetailScreen) edit() (tea.Cmd, bool) {
	if d.data == nil || !hasVerb(d.entry.Schema.Verbs, "update") {
		return nil, false
	}
	if d.inflight() {
		return teach(d.inflightText())(), false
	}
	if !writable(d.session) {
		return writeBlockedFlash(d.session, ""), false
	}
	if !registryWriteAvailable(d.session, d.entry, "update") {
		return writeBlockedFlash(d.session, "no authorizable CLI path for update"), false
	}
	form := NewFormScreen(d.entry, "edit", d.data)
	form.SetFetcher(d.fetcher)
	return func() tea.Msg { return tui.PushScreenMsg{Screen: form} }, true
}

func (d *DetailScreen) yank() tea.Cmd {
	// The clipboard gets the exact ID; only the toast text is sanitized.
	flash := CopyToClipboard(d.id).Flash("Copied: " + safe(d.id))
	return func() tea.Msg { return flash }
}

func (d *DetailScreen) copyCLILine(line string) tea.Cmd {
	flash := CopyToClipboard(line).Flash("Copied: " + safe(line))
	return func() tea.Msg { return flash }
}

func (d *DetailScreen) cliView() CLIView {
	return CLIView{Key: d.entry.Key, ID: d.id, Profile: profileOf(d.session)}
}

// pinScope is the effective session a pin belongs to.
func (d *DetailScreen) pinScope() config.PinScope {
	if d.session == nil {
		return config.PinScope{}
	}
	return config.PinScope{Profile: d.session.Profile(), OrgID: d.session.OrgID(), Region: d.session.Hosts().Region}
}

// pin saves this object as a scoped object pin. Pinning an already pinned
// object changes nothing (unpin lives on Home). A failed save is an error flash.
func (d *DetailScreen) pin() tea.Cmd {
	fail := func(why string) tea.Cmd { return flashCmd("Pin failed: "+safe(why), component.Error) }
	scope := d.pinScope()
	if scope.Profile == "" || scope.Region == "" {
		return fail("no profile and region for this session")
	}
	pins, err := detailPinsLoad(scope)
	if err != nil {
		return fail(err.Error())
	}
	label := strings.Join(strings.Fields(safe(d.deleteLabel())), " ")
	for len(label) > 200 {
		label = string([]rune(label)[:len([]rune(label))-1])
	}
	p := config.ObjectPin(scope, d.entry.Key, d.id, label)
	what := strings.ToLower(d.kind()) + " " + safe(d.deleteLabel())
	for _, e := range pins {
		if e.ID == p.ID {
			return flashCmd("Already pinned: "+what, component.Info)
		}
	}
	if err := detailPinsSave(scope, append(pins, p)); err != nil {
		return fail(err.Error())
	}
	return flashCmd("Pinned "+what, component.Success)
}

func (d *DetailScreen) toggleTab() tea.Cmd {
	d.activeTab = 1 - d.activeTab
	if d.activeTab == 1 {
		return d.fetchAssocIfNeeded()
	}
	return nil
}

func (d *DetailScreen) toggleAll() tea.Cmd {
	d.allFields = !d.allFields
	d.viewport.GotoTop()
	return nil
}

func (d *DetailScreen) refresh() tea.Cmd {
	if d.activeTab == 1 {
		return d.fetchAssoc()
	}
	return d.loadDetail(true)
}

func (d *DetailScreen) confirmBindings() []binding.Binding {
	fwd := func(k tea.KeyMsg) func() tea.Cmd { return func() tea.Cmd { return d.confirmKey(k) } }
	esc := adv(groupAct, 80, "esc", "cancel", []string{"esc"}, fwd(tea.KeyMsg{Type: tea.KeyEsc}), nil)
	if d.typing() {
		return []binding.Binding{
			adv(groupAct, 90, "enter", "check name", []string{"enter"}, fwd(tea.KeyMsg{Type: tea.KeyEnter}), nil),
			esc,
		}
	}
	return []binding.Binding{
		adv(groupAct, 90, "y", d.confirmVerb, []string{"y"}, fwd(keyRune('y')), nil),
		hid(fwd(keyRune('n')), nil, "n"),
		esc,
	}
}

// Bindings are the actions available in the current tab and mode; the footer,
// help and key dispatch all read this one list. D never deletes on the
// Associations tab: that tab's D is the remove-link slot, inert until the graph
// unbind adapter exists (T-4.5); `a` exists only on Fields.
func (d *DetailScreen) Bindings() []binding.Binding {
	j := func() tea.Cmd { return d.handleExportKey(keyRune('j')) }
	J := func() tea.Cmd { return d.handleExportKey(keyRune('J')) }
	switch {
	case d.exporting:
		return []binding.Binding{
			adv(groupAct, 90, "j", "json clipboard", []string{"j"}, j, nil),
			adv(groupAct, 80, "J", "json file", []string{"J"}, J, nil),
			adv(groupAct, 70, "esc", "cancel", []string{"esc"}, func() tea.Cmd { d.exporting = false; return nil }, nil),
		}
	case d.chooser != nil:
		return d.chooserBindings()
	case d.confirming:
		return d.confirmBindings()
	}
	loaded := d.data != nil
	fields := d.activeTab == 0
	canEdit := loaded && hasVerb(d.entry.Schema.Verbs, "update")
	canDelete := loaded && hasVerb(d.entry.Schema.Verbs, "delete")
	editOK := canEdit && !d.inflight() && registryWriteAvailable(d.session, d.entry, "update")
	deleteOK := canDelete && registryWriteAvailable(d.session, d.entry, "delete")
	edit := func() tea.Cmd { c, _ := d.edit(); return c }
	editAlias := func() tea.Cmd {
		c, ok := d.edit()
		if !ok {
			return c
		}
		return tea.Sequence(flashCmd("Edit moved to e", component.Warn), c)
	}
	cli, cliOK := cliLine(d.cliView())

	tabDesc := "associations"
	if !fields {
		tabDesc = "fields"
	}
	// On Fields, tab is the only navigation: a one-entry group would cost the
	// help modal a header and a blank line, so it joins Actions there.
	tabGroup := groupAct
	if !fields {
		tabGroup = groupNav
	}
	refreshDesc := "refresh"
	if d.loadErr != nil {
		refreshDesc = "retry"
	}
	// While a write is in flight, back, delete, edit and actions only explain; the result must land.
	inflight := func() tea.Cmd { return teach(d.inflightText())() }
	inflightKeys := []string{"esc", "D", "e", "E"}
	if d.inflight() { // only then: the provider's A and . must not look taken
		inflightKeys = append(inflightKeys, "A", ".")
	}
	bs := []binding.Binding{
		hid(popCmd, func() bool { return !d.inflight() }, "esc"),
		hid(inflight, d.inflight, inflightKeys...),
		hid(teach("Delete moved to D"), nil, "d"),
		adv(tabGroup, 85, "tab", tabDesc, []string{"tab"}, d.toggleTab, func() bool { return len(d.assocTargets) > 0 && loaded }),
	}
	if fields {
		bs = append(bs,
			adv(groupAct, 70, "D", "delete", []string{"D"}, d.beginDelete, func() bool { return deleteOK && !d.inflight() }),
			hid(d.beginDelete, func() bool { return canDelete && !deleteOK && !d.inflight() }, "D"),
		)
	} else {
		_, _, linkOK := d.selectedLink()
		bs = append(bs,
			adv(groupAct, 70, "D", "remove link", []string{"D"}, d.removeLink, func() bool { return linkOK && !d.inflight() && !d.actPreviewing }),
			hid(d.removeLinkBlocked, func() bool { return !linkOK && !d.inflight() }, "D"),
			adv(groupNav, 88, "enter", "open", []string{"enter"}, d.openAssocDetail, func() bool { return len(d.assocTable.Rows) > 0 && !d.assocLoading }),
			adv(groupNav, 86, "h/l", "target type", []string{"h", "left"}, func() tea.Cmd { return d.cycleTarget(-1) }, nil),
			hid(func() tea.Cmd { return d.cycleTarget(1) }, nil, "l", "right"),
		)
	}
	bs = append(bs,
		adv(groupAct, 75, "e", "edit", []string{"e"}, edit, func() bool { return editOK }),
		hid(edit, func() bool { return canEdit && !editOK }, "e"),
		hid(teach("Export moved to ctrl+e"), func() bool { return !hasVerb(d.entry.Schema.Verbs, "update") }, "e"),
		hid(editAlias, func() bool { return canEdit }, "E"),
		adv(groupAct, 60, "y", "copy id", []string{"y"}, d.yank, nil),
		hid(func() tea.Cmd {
			f := CopyToClipboard(d.id).Flash("Copied: " + safe(d.id))
			return aliasFlash(f, "Copy ID moved to y")
		}, nil, "c"),
		adv(groupAct, 7, "Y", "copy CLI", []string{"Y"}, func() tea.Cmd { return d.copyCLILine(cli) }, func() bool { return loaded && cliOK }),
		adv(groupAct, 8, "ctrl+e", "export", []string{"ctrl+e"}, func() tea.Cmd { d.exporting = true; return nil }, func() bool { return loaded }),
		adv(groupAct, 9, "b", "pin", []string{"b"}, d.pin, func() bool { return loaded }),
		adv(groupAct, 6, "r", refreshDesc, []string{"r"}, d.refresh, nil),
	)
	if fields {
		allDesc := "all fields"
		if d.allFields {
			allDesc = "fewer fields"
		}
		bs = append(bs, adv(groupAct, 5, "a", allDesc, []string{"a"}, d.toggleAll,
			func() bool { return loaded && (d.extraFields > 0 || d.allFields) }))
	}
	switch d.entry.Key {
	case "workflow-templates":
		bs = append(bs,
			adv(groupAct, 74, "n", "new workflow", []string{"n"}, d.newFromTemplate, func() bool { return loaded && writable(d.session) }),
			hid(d.newFromTemplate, func() bool { return !(loaded && writable(d.session)) }, "n"))
	case "ad":
		bs = append(bs, adv(groupNav, 74, "t", "translation rules", []string{"t"}, d.translationRules, func() bool { return loaded && d.id != "" }))
	}
	if loaded && !d.inflight() && !d.actPreviewing {
		bs = append(bs, providerBindings(d.session, DetailObject{ResourceKey: d.entry.Key, ID: d.id, Name: d.name, Data: d.data}, bs)...)
	}
	return bs
}

// newFromTemplate starts workflow authoring seeded from this template.
func (d *DetailScreen) newFromTemplate() tea.Cmd {
	if !writable(d.session) {
		return writeBlockedFlash(d.session, "")
	}
	if d.data != nil {
		var t workflow.Template
		if err := json.Unmarshal(d.data, &t); err == nil && len(t.DSL) > 0 {
			return func() tea.Msg { return tui.PushScreenMsg{Screen: NewWorkflowAuthoringScreen(t)} }
		}
	}
	return nil
}

// translationRules lives under an AD instance (/activedirectories/{id}/translation-rules)
// and only makes sense scoped to one, so it is reached from here rather than as a
// top-level entry. The generic pivot cannot express this: it goes list -> detail,
// and this is detail -> a parameterized list.
func (d *DetailScreen) translationRules() tea.Cmd {
	if d.id == "" {
		return nil
	}
	return func() tea.Msg {
		return tui.PushScreenMsg{Screen: NewListScreen(adTranslationRulesEntry(d.id, d.name))}
	}
}

// Busy lights the header activity indicator while a read or a delete is in flight.
func (d *DetailScreen) Busy() bool {
	return d.loading || d.refreshing || d.assocLoading || d.deleting || d.actBusy()
}

// SafeToLeave is false only while a write (a delete or an action) is in flight;
// leaving mid-read or mid-review just drops the stale result.
func (d *DetailScreen) SafeToLeave() bool { return !d.inflight() }

func (d *DetailScreen) writeBlocked(err error) tea.Cmd {
	return writeBlockedFlash(d.session, safe(err.Error()))
}

// Confirming reports a plan, the action chooser or the export prompt, which owns the next key.
func (d *DetailScreen) Confirming() bool { return d.confirming || d.exporting || d.chooser != nil }

// TextInputActive is true while the delete plan takes a typed name, so q and
// ? are part of the name rather than quit and help.
func (d *DetailScreen) TextInputActive() bool { return d.typing() }

func (d *DetailScreen) handleExportKey(msg tea.KeyMsg) tea.Cmd {
	d.exporting = false
	var flash string
	var err error
	switch msg.String() {
	case "j":
		flash, err = exportSingleToClipboard(d.data)
	case "J":
		flash, err = exportSingleToFile(d.data, d.entry.Key, "json")
	default:
		return nil
	}
	if err != nil {
		return flashCmd("Export error: "+safe(err.Error()), component.Error)
	}
	return flashCmd(safe(flash), component.Info)
}

func (d *DetailScreen) handleAssocKeys(msg tea.KeyMsg) tea.Cmd {
	page := max(1, d.assocTable.Height-1)
	switch {
	case key.Matches(msg, tui.NavKeyMap.Up):
		d.assocTable.MoveCursor(-1)
	case key.Matches(msg, tui.NavKeyMap.Down):
		d.assocTable.MoveCursor(1)
	case key.Matches(msg, tui.NavKeyMap.Top):
		d.assocTable.GoToTop()
	case key.Matches(msg, tui.NavKeyMap.Bottom):
		d.assocTable.GoToBottom()
	case msg.String() == "pgup":
		d.assocTable.MoveCursor(-page)
	case msg.String() == "pgdown":
		d.assocTable.MoveCursor(page)
	}
	return nil
}

// HelpKeys is the footer projection of Bindings ("key:action" pairs).
func (d *DetailScreen) HelpKeys() string { return hints(d.Bindings()) }

// adTranslationRulesEntry synthesizes the list entry for one AD instance's
// translation rules. The endpoint is parameterized by the parent's ID, which
// is why this cannot be a registry entry: there is no single endpoint to
// register.
//
// Rules are read-only here. Creating one means choosing a source type and
// direction and getting an expression right, and a bulk body can carry
// deletions — that belongs with `jc ad translation-rules`, which validates and
// plans it.
func adTranslationRulesEntry(adID, domain string) tui.ResourceEntry {
	name := "Translation Rules"
	if domain != "" {
		name += " — " + domain
	}
	return tui.ResourceEntry{
		Key:          "ad-translation-rules",
		DisplayName:  name,
		Category:     tui.CategoryUserMgmt,
		ClientType:   tui.ClientV2,
		ListEndpoint: transrule.Endpoint(adID),
		ResponseKey:  "rules",
		Schema: schema.ResourceSchema{
			Resource:      "ad-translation-rules",
			APIVersion:    "v2",
			Verbs:         []string{"list", "get"},
			DefaultFields: transrule.DefaultFields,
			IDField:       "objectId",
			NameField:     "source",
		},
	}
}
