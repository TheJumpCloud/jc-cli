package screen

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/output"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

// clipboardWriteFunc is the function used to write to clipboard.
// Overridden in tests to avoid real clipboard access.
var clipboardWriteFunc = clipboard.WriteAll

// ListScreen displays a filterable, sortable list of resources.
type ListScreen struct {
	entry      tui.ResourceEntry
	table      component.Table
	filterBar  component.FilterBar
	spinner    spinner.Model
	fetcher    *fetch.Fetcher
	generation int64

	// onSelect, when set, makes this list a picker: Enter answers the caller
	// with the chosen row instead of pushing a detail screen.
	onSelect   func(id, name string) tea.Cmd
	loading    bool
	err        string
	allFields  bool
	totalCount int
	width      int
	height     int
	exporting  bool
	session    *session.Session
}

func (l *ListScreen) SetSession(s *session.Session) { l.session = s }

// NewListScreen creates a list screen for the given resource.
func NewListScreen(entry tui.ResourceEntry) *ListScreen {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = style.Spinner

	columns := entry.Schema.DefaultFields
	if len(columns) == 0 {
		columns = []string{"id"}
	}

	return &ListScreen{
		entry:     entry,
		table:     component.Table{Columns: columns},
		filterBar: component.NewFilterBar(),
		spinner:   s,
		fetcher:   fetch.NewFetcher(),
	}
}

// SetFetcher allows injecting a custom fetcher (for tests).
func (l *ListScreen) SetFetcher(f *fetch.Fetcher) {
	l.fetcher = f
}

func (l *ListScreen) Title() string { return l.entry.DisplayName }

// TextInputActive reports whether the list screen has active text input.
func (l *ListScreen) TextInputActive() bool {
	return l.filterBar.Focused()
}

func (l *ListScreen) Init() tea.Cmd {
	return tea.Batch(l.spinner.Tick, l.fetchData())
}

func (l *ListScreen) fetchData() tea.Cmd {
	l.loading = true
	l.err = ""
	l.generation = fetch.NextGeneration()
	gen := l.generation

	var filters []filter.Expression
	var search string
	if fb := l.filterBar.Filters(); len(fb) > 0 {
		filters = fb
	}
	search = l.filterBar.SearchTerm()

	// Use POST search endpoint for resources that support it (users, devices).
	if search != "" && l.entry.SearchEndpoint != "" && l.entry.ClientType == tui.ClientV1 {
		return l.fetcher.FetchV1Search(
			l.entry.Key, l.entry.SearchEndpoint, search,
			l.entry.SearchFields, l.sortString(), filters, gen,
		)
	}

	if l.entry.ListFunc != nil {
		var match func([]json.RawMessage) []json.RawMessage
		if search != "" {
			match = func(rows []json.RawMessage) []json.RawMessage { return tui.MatchRows(rows, search) }
		}
		return l.fetcher.FetchCustomList(l.entry.Key, fetch.CustomListFunc(l.entry.ListFunc), match, gen)
	}

	switch l.entry.ClientType {
	case tui.ClientV1:
		opts := api.ListOptions{
			Sort: l.sortString(),
		}
		if len(filters) > 0 {
			opts.Filter = filter.ToV1Queries(filters)
		}
		if search != "" {
			opts.Search = search
		}
		return l.fetcher.FetchV1List(l.entry.Key, l.entry.ListEndpoint, opts, gen)

	case tui.ClientV2:
		opts := api.V2ListOptions{
			Sort:        l.sortString(),
			ResponseKey: l.entry.ResponseKey,
		}
		if len(filters) > 0 {
			opts.Filter = filter.ToV2Queries(filters)
		}
		if search != "" {
			opts.Search = search
		}
		return l.fetcher.FetchV2List(l.entry.Key, l.entry.ListEndpoint, opts, gen)

	default:
		l.loading = false
		l.err = "This resource type is not supported for browsing in the TUI"
		return nil
	}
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

func (l *ListScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		l.width = msg.Width
		l.height = msg.Height
		l.table.Width = msg.Width
		l.table.Height = msg.Height - 8 // Reserve for header, filter, statusbar
		l.filterBar.Width = msg.Width
		return l, nil

	case fetch.ListResultMsg:
		if msg.Generation != l.generation {
			return l, nil // Stale response.
		}
		l.loading = false
		if msg.Err != nil {
			// Treat 404 as empty list — some resources (GSuite, Office 365, Duo)
			// return 404 when the org has no instance configured.
			var apiErr *api.APIError
			if errors.As(msg.Err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
				l.table.Rows = nil
				l.totalCount = 0
				return l, nil
			}
			l.err = msg.Err.Error()
			return l, nil
		}
		data := msg.Data
		if l.entry.FlattenFunc != nil {
			data = l.entry.FlattenFunc(data)
		}
		// Client-side sort for resources without server-side sort support.
		if !l.entry.Schema.SortSupport && l.table.SortField != "" {
			data = sortLocally(data, l.table.SortField, l.table.SortDesc)
		}
		l.table.Rows = data
		l.totalCount = msg.TotalCount
		l.table.Cursor = 0
		l.table.Offset = 0

		// Derive columns from data when schema has no default fields
		// (e.g. system insights tables with varying schemas).
		if len(l.entry.Schema.DefaultFields) == 0 && len(msg.Data) > 0 {
			if cols := component.ExtractColumnNames(msg.Data[0]); len(cols) > 0 {
				l.table.Columns = cols
			}
		}
		return l, nil

	case component.FilterChangedMsg:
		return l, l.fetchData()

	case tui.RefreshListMsg:
		l.fetcher.Cache.InvalidateResource(l.entry.Key)
		return l, l.fetchData()

	case spinner.TickMsg:
		if l.loading {
			var cmd tea.Cmd
			l.spinner, cmd = l.spinner.Update(msg)
			return l, cmd
		}
		return l, nil

	case tea.KeyMsg:
		// When filter bar has focus, delegate to it.
		if l.filterBar.Focused() {
			var cmd tea.Cmd
			l.filterBar, cmd = l.filterBar.Update(msg)
			return l, cmd
		}

		// Export mode: intercept format keys or cancel.
		if l.exporting {
			return l, l.handleExportKey(msg)
		}

		switch {
		case key.Matches(msg, tui.GlobalKeyMap.Back):
			// If filters active, clear them first.
			if len(l.filterBar.Filters()) > 0 || l.filterBar.SearchTerm() != "" {
				l.filterBar.ClearFilters()
				return l, l.fetchData()
			}
			return l, func() tea.Msg { return tui.PopScreenMsg{} }

		case key.Matches(msg, tui.NavKeyMap.Up):
			l.table.MoveCursor(-1)
		case key.Matches(msg, tui.NavKeyMap.Down):
			l.table.MoveCursor(1)
		case key.Matches(msg, tui.NavKeyMap.Top):
			l.table.GoToTop()
		case key.Matches(msg, tui.NavKeyMap.Bottom):
			l.table.GoToBottom()

		case key.Matches(msg, tui.NavKeyMap.Enter):
			return l, l.openDetail()

		case key.Matches(msg, tui.ListKeyMap.Filter):
			l.filterBar.Focus()
			return l, nil

		case key.Matches(msg, tui.ListKeyMap.Sort):
			l.cycleSort()
			if !l.entry.Schema.SortSupport {
				l.table.Rows = sortLocally(l.table.Rows, l.table.SortField, l.table.SortDesc)
				return l, nil
			}
			return l, l.fetchData()

		case key.Matches(msg, tui.ListKeyMap.SortDir):
			l.table.SortDesc = !l.table.SortDesc
			if !l.entry.Schema.SortSupport {
				l.table.Rows = sortLocally(l.table.Rows, l.table.SortField, l.table.SortDesc)
				return l, nil
			}
			return l, l.fetchData()

		case key.Matches(msg, tui.ListKeyMap.Refresh):
			l.fetcher.Cache.InvalidateResource(l.entry.Key)
			return l, l.fetchData()

		case key.Matches(msg, tui.ListKeyMap.AllFields):
			l.toggleAllFields()

		case key.Matches(msg, tui.ListKeyMap.Copy):
			return l, l.copySelectedID()

		case key.Matches(msg, tui.ListKeyMap.Export):
			if len(l.table.Rows) > 0 {
				l.exporting = true
			}

		case msg.String() == "n":
			if l.entry.Key != "workflow-templates" && !hasVerb(l.entry.Schema.Verbs, "create") {
				return l, nil
			}
			if !writable(l.session) {
				return l, writeBlockedFlash(l.session, "")
			}
			// Workflow templates are list/get, so the generic create form
			// does not apply — but "new" should still mean new here. Starting
			// from the catalog without picking a template authors from a
			// scaffold instead. Opening a template first and pressing n there
			// seeds the same flow from that template.
			if l.entry.Key == "workflow-templates" {
				return l, func() tea.Msg {
					return tui.PushScreenMsg{Screen: NewBlankWorkflowAuthoringScreen()}
				}
			}
			if !registryWriteAvailable(l.session, l.entry, "create") {
				return l, writeBlockedFlash(l.session, "no authorizable CLI path for create")
			}
			if hasVerb(l.entry.Schema.Verbs, "create") {
				form := NewFormScreen(l.entry, "create", nil)
				form.SetFetcher(l.fetcher)
				return l, func() tea.Msg {
					return tui.PushScreenMsg{Screen: form}
				}
			}
		}
	}

	return l, nil
}

func (l *ListScreen) openDetail() tea.Cmd {
	row := l.table.SelectedRow()
	if row == nil {
		return nil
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

	// When a caller has taken this list over as a picker, selecting a row
	// answers them instead of drilling into a detail view. This is what lets
	// any existing list stand in as a chooser without a parallel screen.
	if l.onSelect != nil {
		return l.onSelect(id, name)
	}

	return func() tea.Msg {
		return tui.PushScreenMsg{
			Screen: NewDetailScreen(l.entry, id, name),
		}
	}
}

// HelpKeys advertises this list's own keys in the status bar. n has always
// worked on any list with the create verb, and was never shown anywhere.
func (l *ListScreen) HelpKeys() string {
	if l.exporting {
		return "j:json clipboard  c:csv file  J:json file"
	}
	if !writable(l.session) {
		return ""
	}
	var keys []string
	if l.entry.Key == "workflow-templates" {
		keys = append(keys, "n:new workflow")
	} else if registryWriteAvailable(l.session, l.entry, "create") {
		keys = append(keys, "n:new")
	}
	return strings.Join(keys, "  ")
}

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

// sortLocally sorts rows by a field value using string comparison.
func sortLocally(rows []json.RawMessage, field string, desc bool) []json.RawMessage {
	if len(rows) == 0 || field == "" {
		return rows
	}
	sorted := make([]json.RawMessage, len(rows))
	copy(sorted, rows)

	sort.SliceStable(sorted, func(i, j int) bool {
		vi := extractStringField(sorted[i], field)
		vj := extractStringField(sorted[j], field)
		if desc {
			return vi > vj
		}
		return vi < vj
	})
	return sorted
}

// extractStringField extracts a top-level field value as a lowercase string for sorting.
func extractStringField(raw json.RawMessage, field string) string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	v, ok := obj[field]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		// Non-string value — use raw representation.
		return strings.ToLower(strings.Trim(string(v), `"`))
	}
	return strings.ToLower(s)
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

	_ = clipboardWriteFunc(id)
	return func() tea.Msg { return tui.FlashMsg{Text: "Copied: " + id} }
}

func (l *ListScreen) handleExportKey(msg tea.KeyMsg) tea.Cmd {
	l.exporting = false
	switch msg.String() {
	case "j":
		flash, err := exportListToClipboard(l.table.Rows, l.table.Columns)
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	case "c":
		flash, err := exportListToFile(l.table.Rows, l.table.Columns, output.FormatCSV, l.entry.Key, "csv")
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	case "J":
		flash, err := exportListToFile(l.table.Rows, l.table.Columns, output.FormatJSON, l.entry.Key, "json")
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	}
	return nil
}

func (l *ListScreen) toggleAllFields() {
	l.allFields = !l.allFields
	if l.allFields {
		// Show all fields from schema.
		cols := make([]string, len(l.entry.Schema.Fields))
		for i, f := range l.entry.Schema.Fields {
			cols[i] = f.Name
		}
		l.table.Columns = cols
	} else {
		l.table.Columns = l.entry.Schema.DefaultFields
	}
}

func (l *ListScreen) View() string {
	var sb strings.Builder

	header := style.Subtitle.Render(l.entry.DisplayName)
	if l.totalCount > 0 {
		count := component.FormatCount(len(l.table.Rows), l.totalCount)
		header += style.ResourceVerbs.Render(fmt.Sprintf(" (%s items)", count))
	}
	sb.WriteString(header)
	sb.WriteString("\n")
	// Filter bar.
	filterView := l.filterBar.View()
	if filterView != "" {
		sb.WriteString(filterView)
		sb.WriteString("\n")
	}

	if l.loading {
		sb.WriteString(l.spinner.View())
		sb.WriteString(" Loading...")
		sb.WriteString("\n")
		return sb.String()
	}

	if l.err != "" {
		sb.WriteString(style.Error.Render("Error: " + l.err))
		sb.WriteString("\n")
		return sb.String()
	}

	if len(l.table.Rows) == 0 {
		sb.WriteString(style.DimRow.Render("  No results"))
		sb.WriteString("\n")
		return sb.String()
	}

	sb.WriteString(l.table.View())
	sb.WriteString("\n")

	if l.exporting {
		sb.WriteString(style.Help.Render("Export: [j]son clipboard  [c]sv file  [J]son file  [esc] cancel"))
		sb.WriteString("\n")
	}

	return sb.String()
}

// StandardKeys lists the standard keys this screen handles (see
// tui.StandardKeysProvider).
func (*ListScreen) StandardKeys() string {
	return "/:filter  s:sort  c:copy id  e:export  a:all fields  r:refresh"
}
