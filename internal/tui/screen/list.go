package screen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/output"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// ListScreen displays a filterable, sortable, progressively loaded list of
// resources. The committed query (chips + sort) identifies the pages it loads;
// typing in the prompt only previews against the rows already loaded.
type ListScreen struct {
	entry      tui.ResourceEntry
	table      component.Table
	filterBar  component.FilterBar
	spinner    spinner.Model
	frame      int
	ticking    bool
	fetcher    *fetch.Fetcher
	fetcherSet bool
	// generation guards the legacy fetch.ListResultMsg adapter only.
	generation int64

	// onSelect, when set, makes this list a picker: Enter answers the caller
	// with the chosen row instead of pushing a detail screen.
	onSelect  func(id, name string) tea.Cmd
	allFields bool
	width     int
	height    int
	exporting bool
	session   *session.Session

	all         []json.RawMessage // loaded rows, in server order (the table shows a view of them)
	pg          listPager
	loading     bool  // a first-page request is in flight (rows, if any, stay visible)
	loadErr     error // the first page failed and there are no rows to keep
	refreshErr  error // a refresh failed; the older rows are still shown
	notFound    bool  // a known integration answered 404: not configured
	provisional bool  // rows on screen answer the previous query; the new one is loading
	preview     component.QueryInput
	destErr     string
	started     time.Time
	now         func() time.Time

	rebuilds               int // how often the displayed rows were recomputed (tests: never per frame)
	colsDirty              bool
	visibleCols, totalCols int
}

func (l *ListScreen) SetSession(s *session.Session) {
	l.session = s
	if s != nil && s.Fetcher() != nil && !l.fetcherSet {
		l.fetcher = s.Fetcher()
	}
}

// NewListScreen creates a list screen for the given resource.
func NewListScreen(entry tui.ResourceEntry) *ListScreen {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = style.Spinner

	columns := entry.Schema.DefaultFields
	if len(columns) == 0 {
		columns = []string{"id"}
	}
	l := &ListScreen{
		entry:     entry,
		filterBar: component.NewFilterBar(),
		spinner:   s,
		fetcher:   fetch.NewFetcher(),
		now:       time.Now,
	}
	for _, f := range entry.Schema.Fields {
		l.filterBar.Fields = append(l.filterBar.Fields, f.Name)
	}
	l.setColumns(columns)
	return l
}

// NewListScreenForDestination opens the list already showing a saved or linked
// query: dest.Query is the filter prompt's text (one chip per line, see
// destinationQuery) and dest.Sort is "field" or "-field". A query that does not
// parse is not applied; the list says so instead of silently showing everything.
func NewListScreenForDestination(entry tui.ResourceEntry, dest session.Destination) *ListScreen {
	l := NewListScreen(entry)
	search, filters, err := parseDestinationQuery(dest.Query, l.filterBar.Fields)
	if err != nil {
		l.destErr = err.Error()
	} else {
		l.filterBar.SetQuery(search, filters)
	}
	if dest.Sort != "" {
		l.table.SortField, l.table.SortDesc = strings.TrimPrefix(dest.Sort, "-"), strings.HasPrefix(dest.Sort, "-")
	}
	return l
}

// NewListPickerForDestination is NewListScreenForDestination as a chooser.
func NewListPickerForDestination(entry tui.ResourceEntry, dest session.Destination, fn func(id, name string) tea.Cmd) *ListScreen {
	return NewListScreenForDestination(entry, dest).AsPicker(fn)
}

// Destination is the navigation intent that reopens this view.
func (l *ListScreen) Destination() session.Destination {
	q := l.currentQuery()
	return session.Destination{Resource: l.entry.Key, Query: destinationQuery(q.Search, q.Filters), Sort: q.Sort}
}

// SetFetcher allows injecting a custom fetcher (for tests).
func (l *ListScreen) SetFetcher(f *fetch.Fetcher) {
	l.fetcher, l.fetcherSet = f, true
}

func (l *ListScreen) Title() string { return l.entry.DisplayName }

// TextInputActive reports whether the list screen has active text input.
func (l *ListScreen) TextInputActive() bool {
	return l.filterBar.Focused()
}

func (l *ListScreen) Init() tea.Cmd {
	l.ticking = true
	return tea.Batch(l.spinner.Tick, l.startFirst(false))
}

// fetchData requests the first page of the committed query.
func (l *ListScreen) fetchData() tea.Cmd { return l.startFirst(false) }

// tick starts the spinner when no tick is running.
func (l *ListScreen) tick() tea.Cmd {
	if l.ticking {
		return nil
	}
	l.ticking = true
	return l.spinner.Tick
}

func (l *ListScreen) busy() bool { return l.loading || l.pg.inflight() }

func (l *ListScreen) currentQuery() listQuery {
	return listQuery{Search: l.filterBar.SearchTerm(), Filters: l.filterBar.Filters(), Sort: l.sortString()}
}

func (l *ListScreen) sortString() string {
	if l.table.SortField == "" {
		return ""
	}
	if l.table.SortDesc {
		return "-" + l.table.SortField
	}
	return l.table.SortField
}

func (l *ListScreen) previewOn() bool {
	return l.preview.Kind == component.QuerySearch || l.preview.Kind == component.QueryFilter
}

// --- table, rows and cursor

func columnNames(row json.RawMessage) []string { return component.ExtractColumnNames(row) }

// setColumns sets the visible columns as legacy names and as Table v2 specs.
func (l *ListScreen) setColumns(cols []string) {
	sortable := map[string]bool{}
	for _, f := range l.entry.Schema.SortFields {
		sortable[f] = true
	}
	types := map[string]string{}
	for _, f := range l.entry.Schema.Fields {
		types[f.Name] = f.Type
	}
	specs := make([]component.Column, len(cols))
	for i, c := range cols {
		specs[i] = component.Column{Key: c, Title: c}
		if i == 0 {
			specs[i].MinWidth = 6
		}
		if sortable[c] {
			specs[i].Sort = map[string]component.SortType{"int": component.SortNumber, "datetime": component.SortTime, "bool": component.SortBool}[types[c]]
			if specs[i].Sort == component.SortNone {
				specs[i].Sort = component.SortText
			}
		}
	}
	l.table.Columns, l.table.Specs = cols, specs
	if l.table.HorizontalOffset > len(cols) {
		l.table.HorizontalOffset = 0
	}
	l.colsDirty = true
}

// rowKey identifies a row across refreshes and appends.
func (l *ListScreen) rowKey(row json.RawMessage) string {
	if id := tui.RowID(row, l.entry.Schema.IDField); id != "" {
		return "id:" + id
	}
	return "row:" + string(row)
}

func (l *ListScreen) selectedKey() string {
	if row := l.table.SelectedRow(); row != nil {
		return l.rowKey(row)
	}
	return ""
}

// indexOfKey finds a row by key without parsing every row.
func (l *ListScreen) indexOfKey(rows []json.RawMessage, key string) int {
	if key == "" {
		return -1
	}
	var needle []byte
	if id, ok := strings.CutPrefix(key, "id:"); ok {
		needle = []byte(id)
	}
	for i, r := range rows {
		if needle != nil && !bytes.Contains(r, needle) {
			continue
		}
		if l.rowKey(r) == key {
			return i
		}
	}
	return -1
}

// rebuild recomputes the displayed rows from the loaded ones: the committed
// query when only the client can apply it, the prompt's preview, and a local
// sort. It runs when data or the query changes, never per frame. The cursor
// follows keepKey; without it, oldCursor is clamped (a negative one means top).
func (l *ListScreen) rebuild(keepKey string, oldCursor int) {
	l.rebuilds++
	q := l.currentQuery()
	rows := l.all
	if q.filtered() && !l.serverQuery() {
		rows = matchLocal(rows, q.Search, q.Filters)
	}
	if l.previewOn() {
		var fs []filter.Expression
		if l.preview.Kind == component.QueryFilter {
			fs = []filter.Expression{l.preview.Filter}
		}
		rows = matchLocal(rows, l.preview.Search, fs)
	}
	if q.Sort != "" && !l.serverSort() {
		rows = sortLocal(rows, l.table.SortField, l.table.SortDesc)
	}
	l.table.Rows = rows
	switch idx := l.indexOfKey(rows, keepKey); {
	case idx >= 0:
		l.table.Cursor = idx
	case oldCursor >= 0 && len(rows) > 0:
		l.table.Cursor = min(oldCursor, len(rows)-1)
	default:
		l.table.Cursor, l.table.Offset = 0, 0
	}
	l.colsDirty = true
}

// syncPreview follows the prompt text. It never requests anything.
func (l *ListScreen) syncPreview() {
	var next component.QueryInput
	if l.filterBar.Focused() {
		next = component.ParseQueryInput(l.filterBar.Value(), l.filterBar.Fields)
	}
	if next.Kind != component.QuerySearch && next.Kind != component.QueryFilter {
		next = component.QueryInput{Kind: next.Kind, Err: next.Err}
	}
	was := l.previewOn()
	if !was && !(next.Kind == component.QuerySearch || next.Kind == component.QueryFilter) {
		l.preview = next
		return
	}
	if l.preview == next {
		return
	}
	l.preview = next
	l.rebuild(l.selectedKey(), l.table.Cursor)
}

// queryChanged applies a changed chip set: the server is asked only when it
// can filter; otherwise the loaded rows are matched locally.
func (l *ListScreen) queryChanged() tea.Cmd {
	l.preview = component.QueryInput{}
	if l.serverQuery() {
		return l.startFirst(false)
	}
	l.rebuild(l.selectedKey(), l.table.Cursor)
	return nil
}

// --- Update

func (l *ListScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		l.width = msg.Width
		l.height = msg.Height
		l.table.Width = msg.Width
		l.filterBar.Width = msg.Width
		l.colsDirty = true
		return l, nil

	case listPageMsg:
		return l, l.applyPage(msg)

	case fetch.ListResultMsg:
		// Legacy complete-result adapter (custom sources, tests).
		if msg.Generation != l.generation {
			return l, nil
		}
		if msg.Err != nil {
			l.pageFailed(listPageMsg{First: true, Err: msg.Err})
			return l, nil
		}
		res := fetch.PageResult{Rows: msg.Data, Complete: msg.TotalCount <= len(msg.Data), FetchedAt: l.now()}
		if msg.TotalCount > len(msg.Data) {
			n := msg.TotalCount
			res.Total = &n
		}
		if l.entry.FlattenFunc != nil {
			res.Rows = l.entry.FlattenFunc(res.Rows)
		}
		l.applyFirst(res, false)
		return l, nil

	case component.FilterChangedMsg:
		return l, l.queryChanged()

	case tui.RefreshListMsg:
		return l, l.refresh()

	case spinner.TickMsg:
		if !l.busy() {
			l.ticking = false
			return l, nil
		}
		var cmd tea.Cmd
		l.spinner, cmd = l.spinner.Update(msg)
		l.frame++
		return l, cmd

	case tea.KeyMsg:
		if cmd, ok := tui.BindingMap(l.Bindings()).Dispatch(msg); ok {
			return l, cmd
		}
		switch {
		case l.filterBar.Focused():
			var cmd tea.Cmd
			l.filterBar, cmd = l.filterBar.Update(msg)
			l.syncPreview()
			return l, cmd
		case l.exporting:
			l.exporting = false // any other key cancels the format prompt
			return l, nil
		}
		l.fitTable()
		switch {
		case key.Matches(msg, tui.NavKeyMap.Up):
			l.table.MoveCursor(-1)
		case key.Matches(msg, tui.NavKeyMap.Down):
			l.table.MoveCursor(1)
		case key.Matches(msg, tui.NavKeyMap.Top):
			l.table.GoToTop()
		case key.Matches(msg, tui.NavKeyMap.Bottom):
			l.table.GoToBottom()
		default:
			return l, nil
		}
		return l, l.maybeMore()
	}

	return l, nil
}

// refresh refetches the first page without clearing the rows shown.
func (l *ListScreen) refresh() tea.Cmd {
	l.fetcher.Cache.InvalidateResource(l.entry.Key)
	return tea.Batch(l.startFirst(true), l.tick())
}

// stopLoading is Esc while a request is in flight.
func (l *ListScreen) stopLoading() tea.Cmd {
	wasFirst := l.pg.first
	l.cancelLoad()
	l.loading = false
	switch {
	case !wasFirst:
		l.pg.cancelled = true // the rows are kept; m resumes
	case l.provisional || len(l.all) == 0:
		// Nothing on screen answers this query.
		l.all, l.provisional = nil, false
		l.rebuild("", -1)
		l.loadErr = context.Canceled
	}
	return flashCmd("Load cancelled", component.Info)
}

// goBack clears active filters first, then leaves the list.
func (l *ListScreen) goBack() tea.Cmd {
	if l.filterBar.HasChips() {
		l.filterBar.ClearFilters()
		return l.queryChanged()
	}
	return popCmd()
}

func (l *ListScreen) resort(desc bool) tea.Cmd {
	if desc {
		l.table.SortDesc = !l.table.SortDesc
	} else {
		l.cycleSort()
	}
	if l.serverSort() {
		return l.startFirst(false)
	}
	l.rebuild(l.selectedKey(), l.table.Cursor)
	return nil
}

// createAvailable: the resource has a create verb, this is not a picker, and
// the session may perform it. Nothing advertises "n" otherwise.
func (l *ListScreen) createAvailable() bool {
	known := l.entry.Key == "workflow-templates" || hasVerb(l.entry.Schema.Verbs, "create")
	return known && l.onSelect == nil && writable(l.session) &&
		(l.entry.Key == "workflow-templates" || registryWriteAvailable(l.session, l.entry, "create"))
}

// create opens the create form. Every refusal explains itself.
func (l *ListScreen) create() tea.Cmd {
	if l.entry.Key != "workflow-templates" && !hasVerb(l.entry.Schema.Verbs, "create") {
		return nil
	}
	if !writable(l.session) {
		return writeBlockedFlash(l.session, "")
	}
	// Workflow templates are list/get, so the generic create form
	// does not apply, but "new" should still mean new here. Starting
	// from the catalog without picking a template authors from a
	// scaffold instead. Opening a template first and pressing n there
	// seeds the same flow from that template.
	if l.entry.Key == "workflow-templates" {
		return func() tea.Msg { return tui.PushScreenMsg{Screen: NewBlankWorkflowAuthoringScreen()} }
	}
	if !registryWriteAvailable(l.session, l.entry, "create") {
		return writeBlockedFlash(l.session, "no authorizable CLI path for create")
	}
	form := NewFormScreen(l.entry, "create", nil)
	form.SetFetcher(l.fetcher)
	return func() tea.Msg { return tui.PushScreenMsg{Screen: form} }
}

func (l *ListScreen) cliView() CLIView {
	return CLIView{
		Key: l.entry.Key, Filters: l.filterBar.Filters(), Search: l.filterBar.SearchTerm(),
		Sort: l.sortString(), Profile: profileOf(l.session),
	}
}

// Busy lights the header activity indicator while pages are loading.
func (l *ListScreen) Busy() bool { return l.busy() }

// SafeToLeave: a list only reads, so leaving mid-load just drops the result.
func (l *ListScreen) SafeToLeave() bool { return true }

// pinQuery saves the committed query as a pin. The store validates it (a
// credential-looking field is refused) and failure is shown, not swallowed.
func (l *ListScreen) pinQuery() tea.Cmd {
	scope := pinScopeOf(l.session)
	pin := queryPin(scope, l.entry.Key, l.entry.DisplayName, l.currentQuery())
	added, err := savePinned(scope, pin)
	switch {
	case err != nil:
		return flashCmd("Pin failed: "+safe(err.Error()), component.Error)
	case !added:
		return flashCmd("Already pinned: "+safe(pin.Label), component.Info)
	}
	return flashCmd("Pinned: "+safe(pin.Label), component.Success)
}

// Bindings are the actions for the current mode; footer, help and dispatch
// all read this one list.
func (l *ListScreen) Bindings() []binding.Binding {
	switch {
	case l.filterBar.Focused():
		fwd := func(m tea.KeyMsg) func() tea.Cmd {
			return func() tea.Cmd {
				var cmd tea.Cmd
				l.filterBar, cmd = l.filterBar.Update(m)
				l.syncPreview()
				return cmd
			}
		}
		typed := l.filterBar.Value() != ""
		return []binding.Binding{
			adv(groupAct, 90, "enter", "apply", []string{"enter"}, fwd(tea.KeyMsg{Type: tea.KeyEnter}), func() bool { return typed }),
			adv(groupAct, 80, "esc", "done", []string{"esc"}, fwd(tea.KeyMsg{Type: tea.KeyEsc}), nil),
			adv(groupAct, 70, "tab", "field", []string{"tab"}, fwd(tea.KeyMsg{Type: tea.KeyTab}), func() bool { return l.filterBar.CanComplete() }),
			adv(groupAct, 60, "backspace", "remove chip", []string{"backspace"}, fwd(tea.KeyMsg{Type: tea.KeyBackspace}), func() bool { return !typed && l.filterBar.HasChips() }),
		}
	case l.exporting:
		exp := func(r rune) func() tea.Cmd { return func() tea.Cmd { return l.handleExportKey(keyRune(r)) } }
		return []binding.Binding{
			adv(groupAct, 90, "j", "json clipboard", []string{"j"}, exp('j'), nil),
			adv(groupAct, 80, "c", "csv file", []string{"c"}, exp('c'), nil),
			adv(groupAct, 70, "J", "json file", []string{"J"}, exp('J'), nil),
			adv(groupAct, 60, "esc", "cancel", []string{"esc"}, func() tea.Cmd { l.exporting = false; return nil }, nil),
		}
	}
	picker := l.onSelect != nil
	rows := func() bool { return len(l.table.Rows) > 0 }
	q := l.currentQuery()
	filtered := l.filterBar.HasChips()
	sortable := len(l.entry.Schema.SortFields) > 0
	newDesc := "new"
	if l.entry.Key == "workflow-templates" {
		newDesc = "new workflow"
	}
	createKnown := (l.entry.Key == "workflow-templates" || hasVerb(l.entry.Schema.Verbs, "create")) && !picker
	createOK := l.createAvailable()
	openDesc := "open"
	if picker {
		openDesc = "select"
	}
	line, cliOK := cliLine(l.cliView())
	moreDesc := "more"
	if l.pg.pageErr != nil {
		moreDesc = "retry page"
	} else if l.pg.cancelled {
		moreDesc = "resume"
	}
	canMore := func() bool { return l.pageable() && l.pg.more && !l.pg.inflight() }

	bs := []binding.Binding{
		adv(groupNav, 90, "enter", openDesc, []string{"enter"}, l.openDetail, func() bool { return !l.provisional && rows() }),
		adv(groupNav, 80, "/", "filter", []string{"/"}, func() tea.Cmd { l.filterBar.Focus(); l.syncPreview(); return nil }, nil),
		adv(groupNav, 79, "esc", "cancel load", []string{"esc"}, l.stopLoading, func() bool { return l.pg.inflight() }),
		adv(groupNav, 78, "esc", "clear filter", []string{"esc"}, l.goBack, func() bool { return filtered }),
		hid(l.goBack, func() bool { return !filtered }, "esc"),
		adv(groupAct, 70, "s", "sort", []string{"s"}, func() tea.Cmd { return l.resort(false) }, func() bool { return sortable }),
		hid(func() tea.Cmd { return l.resort(true) }, func() bool { return sortable }, "S"),
		adv(groupAct, 75, "n", newDesc, []string{"n"}, l.create, func() bool { return createOK }),
		hid(l.create, func() bool { return createKnown && !createOK }, "n"),
		adv(groupAct, 65, "m", moreDesc, []string{"m"}, l.loadMore, canMore),
		adv(groupAct, 60, "y", "copy id", []string{"y"}, l.copySelectedID, rows),
		hid(func() tea.Cmd {
			cmd := l.copySelectedID()
			if cmd == nil {
				return nil
			}
			f := cmd().(tui.FlashMsg)
			return aliasFlash(f, "Copy ID moved to y")
		}, rows, "c"),
		adv(groupAct, 7, "Y", "copy CLI", []string{"Y"}, func() tea.Cmd { return copyCLI(line) }, func() bool { return cliOK }),
		adv(groupAct, 8, "ctrl+e", "export", []string{"ctrl+e"}, func() tea.Cmd { l.exporting = true; return nil }, func() bool { return rows() && !picker }),
		hid(teach("Export moved to ctrl+e"), nil, "e"),
		adv(groupAct, 55, "l", "cols", []string{"l", "right"}, func() tea.Cmd { l.scrollCols(1); return nil }, func() bool { return l.hiddenRight() > 0 }),
		adv(groupAct, 54, "h", "cols back", []string{"h", "left"}, func() tea.Cmd { l.scrollCols(-1); return nil }, func() bool { return l.table.HorizontalOffset > 0 }),
		adv(groupAct, 9, "b", "pin query", []string{"b"}, l.pinQuery, func() bool { return !picker && (q.filtered() || q.Sort != "") }),
		adv(groupAct, 6, "r", "refresh", []string{"r"}, l.refresh, nil),
		adv(groupAct, 5, "a", "all fields", []string{"a"}, func() tea.Cmd { l.toggleAllFields(); return nil }, func() bool { return len(l.entry.Schema.Fields) > 0 && rows() }),
	}
	return bs
}

func (l *ListScreen) scrollCols(delta int) {
	l.table.ScrollHorizontal(delta)
	l.colsDirty = true
}

func (l *ListScreen) openDetail() tea.Cmd {
	row := l.table.SelectedRow()
	if row == nil {
		return nil
	}

	if l.onSelect != nil {
		id := component.ExtractID(row, l.entry.Schema.IDField)
		if id == "" {
			return nil
		}
		return l.onSelect(id, component.ExtractName(row, l.entry.Schema.NameField))
	}

	// Pivot navigation: redirect Enter to a different resource's detail screen.
	if l.entry.PivotField != "" && l.entry.PivotTargetKey != "" {
		pivotID := component.ExtractID(row, l.entry.PivotField)
		if pivotID == "" {
			return nil
		}
		targetEntry, ok := tui.RegistryByKey()[l.entry.PivotTargetKey]
		if !ok {
			return nil
		}
		return func() tea.Msg {
			return tui.PushScreenMsg{
				Screen: NewDetailScreen(targetEntry, pivotID, ""),
			}
		}
	}

	id := component.ExtractID(row, l.entry.Schema.IDField)
	if id == "" {
		return nil
	}

	name := component.ExtractName(row, l.entry.Schema.NameField)

	return func() tea.Msg {
		return tui.PushScreenMsg{
			Screen: NewDetailScreen(l.entry, id, name),
		}
	}
}

// HelpKeys is the footer projection of Bindings ("key:action" pairs).
func (l *ListScreen) HelpKeys() string { return hints(l.Bindings()) }

// Confirming reports the export format prompt, which owns the next key.
func (l *ListScreen) Confirming() bool { return l.exporting }

// AsPicker turns the list into a chooser: Enter calls fn with the selected
// row's ID and name rather than opening the detail screen. fn is expected to
// pop this screen itself, so the caller controls where selection returns to.
func (l *ListScreen) AsPicker(fn func(id, name string) tea.Cmd) *ListScreen {
	l.onSelect = fn
	return l
}

func (l *ListScreen) cycleSort() {
	sortFields := l.entry.Schema.SortFields
	if len(sortFields) == 0 {
		return
	}

	current := l.table.SortField
	idx := -1
	for i, f := range sortFields {
		if f == current {
			idx = i
			break
		}
	}

	next := (idx + 1) % len(sortFields)
	l.table.SortField = sortFields[next]
	l.table.SortDesc = false
}

func (l *ListScreen) copySelectedID() tea.Cmd {
	row := l.table.SelectedRow()
	if row == nil {
		return nil
	}

	// Use the schema ID field, falling back to pivot field for pivot-based screens.
	idField := l.entry.Schema.IDField
	if idField == "" {
		idField = l.entry.PivotField
	}
	if idField == "" {
		return nil
	}

	id := component.ExtractID(row, idField)
	if id == "" {
		return nil
	}

	flash := CopyToClipboard(id).Flash("Copied: " + id)
	return func() tea.Msg { return flash }
}

// exportScope says what an export would contain.
func (l *ListScreen) exportScope() (text string, partial bool) {
	shown, loaded := len(l.table.Rows), len(l.all)
	switch {
	case l.pg.complete && shown == loaded:
		return fmt.Sprintf("all %d rows", shown), false
	case l.pg.complete:
		return fmt.Sprintf("%d of %d rows (all loaded)", shown, loaded), false
	case l.pg.total != nil:
		return fmt.Sprintf("%d loaded rows of %d", shown, *l.pg.total), true
	}
	return fmt.Sprintf("%d loaded rows", shown), true
}

func (l *ListScreen) handleExportKey(msg tea.KeyMsg) tea.Cmd {
	l.exporting = false
	scope, partial := l.exportScope()
	var flash string
	var err error
	switch msg.String() {
	case "j":
		flash, err = exportListToClipboard(l.table.Rows, l.table.Columns)
	case "c":
		flash, err = exportListToFile(l.table.Rows, l.table.Columns, output.FormatCSV, l.entry.Key, "csv")
	case "J":
		flash, err = exportListToFile(l.table.Rows, l.table.Columns, output.FormatJSON, l.entry.Key, "json")
	default:
		return nil
	}
	if err != nil {
		return flashCmd("Export error: "+safe(err.Error()), component.Error)
	}
	f := tui.FlashMsg{Text: flash, Severity: component.Success}
	if partial {
		// Prefix, not suffix: a long file path would push the caveat off screen.
		f.Text = "Partial export (" + scope + "): " + f.Text
		f.Severity = component.Warn
	}
	return func() tea.Msg { return f }
}

func (l *ListScreen) toggleAllFields() {
	l.allFields = !l.allFields
	if l.allFields {
		// Show all fields from schema.
		cols := make([]string, len(l.entry.Schema.Fields))
		for i, f := range l.entry.Schema.Fields {
			cols[i] = f.Name
		}
		l.setColumns(cols)
	} else {
		l.setColumns(l.entry.Schema.DefaultFields)
	}
}

// --- View

var gapRe = regexp.MustCompile(`\s{2,}`)

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

func ago(d time.Duration) string {
	switch {
	case d < 5*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}

func (l *ListScreen) noun() string { return strings.ToLower(safe(l.entry.DisplayName)) }

func (l *ListScreen) titleLine() string {
	t := style.Subtitle.Render(safe(l.entry.DisplayName))
	var parts []string
	if len(l.all) > 0 || l.pg.complete {
		c := l.countText()
		if shown := len(l.table.Rows); shown != len(l.all) {
			c = fmt.Sprintf("%d match · %s", shown, c)
		}
		parts = append(parts, c)
	}
	switch {
	case l.provisional:
		parts = append(parts, "showing previous results while searching")
	case l.loading && len(l.all) > 0:
		parts = append(parts, "refreshing")
	case l.pg.pageErr == nil && l.pg.inflight() && !l.pg.first:
		parts = append(parts, "loading more")
	}
	if !l.pg.fetchedAt.IsZero() && !l.provisional {
		parts = append(parts, "updated "+ago(l.now().Sub(l.pg.fetchedAt)))
	}
	if len(parts) > 0 {
		t += style.ResourceVerbs.Render("  " + strings.Join(parts, " · "))
	}
	return fit(t, l.width)
}

// promptHint is the scoped help under the prompt: what the typed text means
// and what Enter and Esc will do.
func (l *ListScreen) promptHint() string {
	enter := "enter: search the server"
	if !l.serverQuery() {
		enter = "enter: match loaded rows (local, partial)"
		if l.pg.complete {
			enter = "enter: match rows (local)"
		}
	}
	switch l.preview.Kind {
	case component.QuerySearch, component.QueryFilter:
		return fmt.Sprintf("preview of loaded rows: %d of %d match · %s", len(l.table.Rows), len(l.all), enter)
	case component.QueryMalformed:
		if l.filterBar.Value() != "" {
			return "incomplete: " + l.preview.Err
		}
	}
	if l.filterBar.HasChips() {
		return "esc: stop typing (esc again clears filters) · bksp: remove chip · tab: field"
	}
	return "text, field=value or ~search · tab: field · esc: stop typing"
}

// chromeLines counts every line except the table rows.
func (l *ListScreen) chromeLines() int {
	n := 1 + 1 // title, status
	if l.filterBar.HasChips() {
		n++
	}
	if l.filterBar.Focused() {
		n += 2
		if l.filterBar.Err() != "" {
			n++
		}
	}
	if l.exporting {
		n += 2
	}
	return n
}

// fitTable sizes the table to the lines left once the chrome is placed.
func (l *ListScreen) fitTable() {
	h := 0
	if l.height > 0 {
		h = max(1, l.height-l.chromeLines()-2) // 2: table header and its rule
	}
	if l.table.Height != h {
		l.table.Height = h
		l.colsDirty = true
	}
}

// measureCols finds how many columns the table shows (its header's cells are
// separated by two or more spaces) so hidden ones can be reported.
func (l *ListScreen) measureCols() {
	l.fitTable()
	l.colsDirty = false
	l.totalCols, l.visibleCols = len(l.table.Specs), 0
	if l.table.Width <= 0 {
		return
	}
	first, _, _ := strings.Cut(ansi.Strip(l.table.View()), "\n")
	if first = strings.TrimSpace(first); first != "" {
		l.visibleCols = len(gapRe.Split(first, -1))
	}
}

func (l *ListScreen) hiddenRight() int {
	if l.colsDirty {
		l.measureCols()
	}
	if l.visibleCols == 0 {
		return 0
	}
	return max(0, l.totalCols-1-l.table.HorizontalOffset-(l.visibleCols-1))
}

// statusLine is the one line under the table. Problems come first so that
// truncation drops the least important text.
func (l *ListScreen) statusLine() string {
	var s []string
	warn := func(t string) { s = append(s, style.Error.Render(t)) }
	if l.destErr != "" {
		warn("query not applied: " + safe(l.destErr))
	}
	if l.refreshErr != nil {
		warn("refresh failed (showing older data): " + safe(l.refreshErr.Error()))
	}
	switch {
	case l.pg.pageErr != nil:
		msg := "page failed (rows kept): " + safe(l.pg.pageErr.Error())
		var fe *fetch.FetchError
		if errors.As(l.pg.pageErr, &fe) && fe.RetryAfter > 0 {
			msg += fmt.Sprintf(" · the server asks for %ds", int((fe.RetryAfter+time.Second-1)/time.Second))
		}
		warn(msg + " · m: retry")
	case l.pg.inflight() && !l.pg.first:
		s = append(s, l.spinner.View()+" loading more…")
	case l.pg.cancelled:
		s = append(s, "load cancelled · m: resume")
	case l.pg.more:
		s = append(s, "more available: scroll down or m to load")
	case l.pg.loopNote != "":
		s = append(s, l.pg.loopNote)
	case l.pg.capped:
		s = append(s, "capped: not every row is loaded")
	}
	q := l.currentQuery()
	if q.filtered() && !l.serverQuery() {
		scope := "local, partial: matches among the loaded rows only"
		if l.pg.complete {
			scope = "local match: every row is loaded"
		}
		s = append(s, scope)
	}
	if q.Sort != "" {
		dir := "asc"
		if l.table.SortDesc {
			dir = "desc"
		}
		how := "server"
		if !l.serverSort() {
			how = "local, partial"
			if l.pg.complete {
				how = "local"
			}
		}
		s = append(s, fmt.Sprintf("sort %s %s (%s)", safe(l.table.SortField), dir, how))
	}
	if l.hiddenRight() > 0 || l.table.HorizontalOffset > 0 {
		s = append(s, fmt.Sprintf("%d of %d columns shown · h/l scroll", l.visibleCols, l.totalCols))
	}
	return style.DimRow.Render(fit(strings.Join(s, " · "), l.width))
}

func (l *ListScreen) panelActions() []key.Binding {
	var out []key.Binding
	if l.filterBar.HasChips() {
		out = append(out, key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "clear filter")))
	}
	if l.createAvailable() {
		out = append(out, key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")))
	}
	return append(out, key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")))
}

// body renders the area between the prompt and the status line.
func (l *ListScreen) body(h int) string {
	w := l.width
	rows := len(l.table.Rows)
	switch {
	case l.loadErr != nil:
		p := component.ErrorPanel{Width: w, Height: h, Err: l.loadErr, Actions: l.panelActions()}
		if l.notFound {
			p.Integration = integrationName(l.entry.Key)
		}
		if l.session != nil {
			hs := l.session.Hosts()
			p.Host, p.Region = hs.V1, hs.Region
			if l.entry.ClientType == tui.ClientV2 {
				p.Host = hs.V2
			}
		}
		return p.View()
	case l.loading && len(l.all) == 0:
		return component.Loading{Width: w, Height: h, Noun: l.noun(), Started: l.started, Now: l.now, Frame: l.frame,
			Actions: []key.Binding{key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))}}.View()
	case rows == 0:
		filter := l.currentQuery().text()
		if l.previewOn() {
			filter = strings.TrimSpace(filter + " " + l.filterBar.Value())
		}
		return component.Empty{Width: w, Height: h, Noun: l.noun(), Filter: safe(filter), Actions: l.panelActions()}.View()
	}
	return l.table.View()
}

func (l *ListScreen) View() string {
	if l.width <= 0 || l.height <= 0 { // not sized yet: a plain, unframed fallback
		if len(l.table.Rows) == 0 {
			return l.titleLine() + "\n  No results\n"
		}
		return l.titleLine() + "\n" + l.table.View() + "\n"
	}
	l.fitTable()
	var out []string
	out = append(out, l.titleLine())
	if c := l.filterBar.ChipsView(l.width); c != "" {
		out = append(out, c)
	}
	if l.filterBar.Focused() {
		out = append(out, l.filterBar.Prompt(), style.Help.Render(fit(safe(l.promptHint()), l.width)))
		if e := l.filterBar.Err(); e != "" {
			out = append(out, style.Error.Render(fit(safe(e), l.width)))
		}
	}
	hasTable := len(l.table.Rows) > 0 && l.loadErr == nil && !(l.loading && len(l.all) == 0)
	if hasTable {
		out = append(out, l.table.View())
	} else {
		h := max(1, l.height-len(out)-1-map[bool]int{true: 2, false: 0}[l.exporting])
		out = append(out, l.body(h))
	}
	out = append(out, l.statusLine())
	if l.exporting {
		scope, partial := l.exportScope()
		head := style.Help.Render(fit("Export: "+scope, l.width))
		if partial {
			head = style.Error.Render(fit("Export: "+scope+" (partial) — not every row is loaded", l.width))
		}
		out = append(out, head, style.Help.Render(fit("[j]son clipboard  [c]sv file  [J]son file  [esc] cancel", l.width)))
	}
	return strings.Join(out, "\n") + "\n"
}
