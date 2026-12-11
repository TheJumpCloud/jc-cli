package screen

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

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

// DetailScreen shows all fields of a single resource.
type DetailScreen struct {
	entry      tui.ResourceEntry
	id         string
	name       string
	data       json.RawMessage
	viewport   viewport.Model
	spinner    spinner.Model
	fetcher    *fetch.Fetcher
	generation int64
	loading    bool
	allFields  bool
	err        string
	width      int
	height     int
	ready      bool

	exporting   bool
	deleting    bool  // a delete is in flight
	confirming  bool  // delete confirmation active
	deleteGen   int64 // generation for the in-flight delete
	session     *session.Session
	deletePlan  *session.Action
	deleteInput string
	deleteTyped bool

	// Associations tab state.
	activeTab      int // 0=fields, 1=associations
	assocTargets   []string
	assocTargetIdx int
	assocData      map[string][]json.RawMessage
	assocLoading   bool
	assocErr       string
	assocTable     component.Table
	assocGen       int64
	assocNames     map[string]string // id → resolved name (shared across target types)
}

func (d *DetailScreen) SetSession(s *session.Session) {
	d.session = s
	d.confirming = false
	d.deletePlan = nil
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

	return &DetailScreen{
		entry:        entry,
		id:           id,
		name:         name,
		spinner:      s,
		fetcher:      fetch.NewFetcher(),
		assocTargets: targets,
		assocData:    make(map[string][]json.RawMessage),
		assocTable:   component.Table{Columns: []string{"type", "id"}},
		assocNames:   make(map[string]string),
	}
}

// SetFetcher allows injecting a custom fetcher (for tests).
func (d *DetailScreen) SetFetcher(f *fetch.Fetcher) {
	d.fetcher = f
}

func (d *DetailScreen) Title() string {
	if d.name != "" {
		return d.name
	}
	return d.id
}

func (d *DetailScreen) Init() tea.Cmd {
	return tea.Batch(d.spinner.Tick, d.fetchDetail())
}

func (d *DetailScreen) fetchDetail() tea.Cmd {
	d.loading = true
	d.err = ""
	d.generation = fetch.NextGeneration()
	gen := d.generation

	if d.entry.ListFunc != nil {
		idField := d.entry.Schema.IDField
		return d.fetcher.FetchCustomDetail(d.entry.Key, fetch.CustomListFunc(d.entry.ListFunc),
			func(r json.RawMessage) string { return tui.RowID(r, idField) }, d.id, gen)
	}

	switch d.entry.ClientType {
	case tui.ClientV1:
		return d.fetcher.FetchV1Detail(d.entry.Key, d.entry.ListEndpoint, d.id, gen)
	case tui.ClientV2:
		if d.entry.DetailViaList {
			// Resources with no single-get endpoint (e.g. /applemdms).
			return d.fetcher.FetchV2DetailViaList(d.entry.Key, d.entry.ListEndpoint, d.id, gen)
		}
		return d.fetcher.FetchV2Detail(d.entry.Key, d.entry.ListEndpoint, d.id, gen)
	default:
		return nil
	}
}

func (d *DetailScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		d.width = msg.Width
		d.height = msg.Height
		headerHeight := 3
		if !d.ready {
			d.viewport = viewport.New(msg.Width, msg.Height-headerHeight-2)
			d.ready = true
		} else {
			d.viewport.Width = msg.Width
			d.viewport.Height = msg.Height - headerHeight - 2
		}
		if d.data != nil {
			d.viewport.SetContent(d.renderFields())
		}
		return d, nil

	case fetch.DetailResultMsg:
		if msg.Generation != d.generation {
			return d, nil
		}
		d.loading = false
		if msg.Err != nil {
			d.err = msg.Err.Error()
			return d, nil
		}
		d.data = msg.Data
		// Extract name from data if we didn't have it.
		if d.name == "" && d.entry.Schema.NameField != "" {
			d.name = component.ExtractName(msg.Data, d.entry.Schema.NameField)
		}
		if d.ready {
			d.viewport.SetContent(d.renderFields())
		}
		return d, nil

	case spinner.TickMsg:
		if d.loading {
			var cmd tea.Cmd
			d.spinner, cmd = d.spinner.Update(msg)
			return d, cmd
		}
		return d, nil

	case fetch.AssociationsResultMsg:
		if msg.Generation != d.assocGen {
			return d, nil
		}
		d.assocLoading = false
		if msg.Err != nil {
			d.assocErr = msg.Err.Error()
			return d, nil
		}
		d.assocData[msg.TargetType] = msg.Data
		d.assocTable.Rows = msg.Data
		d.assocTable.Cursor = 0
		d.assocTable.Offset = 0
		d.enrichAssocRows()
		return d, d.resolveAssocNames()

	case fetch.AssocNamesResolvedMsg:
		if msg.Generation != d.assocGen {
			return d, nil
		}
		for id, name := range msg.Names {
			d.assocNames[id] = name
		}
		d.enrichAssocRows()
		return d, nil

	case fetch.MutationResultMsg:
		if msg.Generation != d.deleteGen {
			return d, nil
		}
		d.confirming = false
		d.deleting = false
		if msg.Err != nil {
			d.err = msg.Err.Error()
			return d, nil
		}
		displayName := d.entry.DisplayName
		return d, tea.Batch(
			func() tea.Msg { return tui.FlashMsg{Text: "Deleted " + displayName} },
			func() tea.Msg { return tui.PopScreenMsg{} },
			func() tea.Msg { return tui.RefreshListMsg{} },
		)

	case tea.KeyMsg:
		if cmd, ok := tui.BindingMap(d.Bindings()).Dispatch(msg); ok {
			return d, cmd
		}
		switch {
		case d.exporting:
			d.exporting = false // any other key cancels the format prompt
			return d, nil
		case d.confirming:
			d.typeDeleteName(msg)
			return d, nil
		case d.activeTab == 1:
			return d, d.handleAssocKeys(msg)
		}
		var cmd tea.Cmd
		d.viewport, cmd = d.viewport.Update(msg)
		return d, cmd
	}

	return d, nil
}

// beginDelete opens the guarded typed-name delete prompt. It is the only way
// to start a delete, and every refusal explains itself.
func (d *DetailScreen) beginDelete() tea.Cmd {
	if d.data == nil || !hasVerb(d.entry.Schema.Verbs, "delete") {
		return nil
	}
	plan, _ := json.Marshal(map[string]string{"operation": "delete", "id": d.id})
	if !writable(d.session) {
		return writeBlockedFlash(d.session, "")
	}
	if !registryWriteAvailable(d.session, d.entry, "delete") {
		return writeBlockedFlash(d.session, "no authorizable CLI path for delete")
	}
	a := session.NewAction(d.entry.WritePath("delete"), []string{d.id}, plan)
	if err := d.session.Check(a); err != nil {
		return d.writeBlocked(err)
	}
	d.deletePlan = &a
	d.deleteInput = ""
	d.deleteTyped = false
	d.confirming = true
	return nil
}

func (d *DetailScreen) cancelPrompt() tea.Cmd {
	d.exporting, d.confirming, d.deletePlan = false, false, nil
	return nil
}

func (d *DetailScreen) deleteLabel() string {
	if d.name != "" {
		return d.name
	}
	return d.id
}

// checkName arms the final confirmation once the typed name matches.
func (d *DetailScreen) checkName() tea.Cmd {
	if d.deleteInput == d.deleteLabel() {
		d.deleteTyped = true
	} else {
		d.deleteInput = ""
	}
	return nil
}

func (d *DetailScreen) typeDeleteName(msg tea.KeyMsg) {
	if !d.needsTypedName() {
		return
	}
	switch msg.Type {
	case tea.KeyBackspace:
		if r := []rune(d.deleteInput); len(r) > 0 {
			d.deleteInput = string(r[:len(r)-1])
		}
	case tea.KeySpace: // terminals send space as KeySpace, not KeyRunes
		d.deleteInput += " "
	case tea.KeyRunes:
		d.deleteInput += string(msg.Runes)
	}
}

func (d *DetailScreen) edit() (tea.Cmd, bool) {
	if d.data == nil || !hasVerb(d.entry.Schema.Verbs, "update") {
		return nil, false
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
	flash := CopyToClipboard(d.id).Flash("Copied: " + d.id)
	return func() tea.Msg { return flash }
}

func (d *DetailScreen) cliView() CLIView {
	return CLIView{Key: d.entry.Key, ID: d.id, Profile: profileOf(d.session)}
}

func (d *DetailScreen) toggleTab() tea.Cmd {
	d.activeTab = 1 - d.activeTab
	if d.activeTab == 1 {
		return d.fetchAssocIfNeeded()
	}
	return nil
}

// Bindings are the actions available in the current tab and mode; the footer,
// help and key dispatch all read this one list. D never deletes on the
// Associations tab: that tab's D is the remove-link slot, inert until T-4.3.
func (d *DetailScreen) Bindings() []binding.Binding {
	j := func() tea.Cmd { return d.handleExportKey(keyRune('j')) }
	J := func() tea.Cmd { return d.handleExportKey(keyRune('J')) }
	switch {
	case d.exporting:
		return []binding.Binding{
			adv(groupAct, 90, "j", "json clipboard", []string{"j"}, j, nil),
			adv(groupAct, 80, "J", "json file", []string{"J"}, J, nil),
			adv(groupAct, 70, "esc", "cancel", []string{"esc"}, d.cancelPrompt, nil),
		}
	case d.confirming && d.needsTypedName():
		return []binding.Binding{
			adv(groupAct, 90, "enter", "check name", []string{"enter"}, d.checkName, nil),
			adv(groupAct, 80, "esc", "cancel", []string{"esc"}, d.cancelPrompt, nil),
		}
	case d.confirming:
		return []binding.Binding{
			adv(groupAct, 90, "y", "delete", []string{"y"}, d.executeDelete, nil),
			adv(groupAct, 80, "esc", "cancel", []string{"esc"}, d.cancelPrompt, nil),
		}
	}
	loaded := d.data != nil
	fields := d.activeTab == 0
	canEdit := loaded && hasVerb(d.entry.Schema.Verbs, "update")
	canDelete := loaded && hasVerb(d.entry.Schema.Verbs, "delete")
	editOK := canEdit && registryWriteAvailable(d.session, d.entry, "update")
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
	// While a delete is in flight, esc and D only explain; the result must land.
	inflight := teach("Delete in progress, wait for it to finish")
	bs := []binding.Binding{
		hid(popCmd, func() bool { return !d.deleting }, "esc"),
		hid(inflight, func() bool { return d.deleting }, "esc", "D"),
		hid(teach("Delete moved to D"), nil, "d"),
		adv(groupNav, 85, "tab", tabDesc, []string{"tab"}, d.toggleTab, func() bool { return len(d.assocTargets) > 0 && loaded }),
	}
	if fields {
		bs = append(bs,
			adv(groupAct, 70, "D", "delete", []string{"D"}, d.beginDelete, func() bool { return deleteOK && !d.deleting }),
			hid(d.beginDelete, func() bool { return canDelete && !deleteOK && !d.deleting }, "D"),
		)
	} else {
		bs = append(bs,
			hid(teach("Remove link arrives in a later update"), nil, "D"),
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
			f := CopyToClipboard(d.id).Flash("Copied: " + d.id)
			return aliasFlash(f, "Copy ID moved to y")
		}, nil, "c"),
		adv(groupAct, 7, "Y", "copy CLI", []string{"Y"}, func() tea.Cmd { return copyCLI(cli) }, func() bool { return loaded && cliOK }),
		adv(groupAct, 8, "ctrl+e", "export", []string{"ctrl+e"}, func() tea.Cmd { d.exporting = true; return nil }, func() bool { return loaded }),
		adv(groupAct, 6, "r", "refresh", []string{"r"}, func() tea.Cmd {
			if d.activeTab == 1 {
				return d.fetchAssoc()
			}
			return d.fetchDetail()
		}, nil),
		adv(groupAct, 5, "a", "all fields", []string{"a"}, func() tea.Cmd {
			d.allFields = !d.allFields
			if d.data != nil && d.ready {
				d.viewport.SetContent(d.renderFields())
			}
			return nil
		}, func() bool { return fields && loaded }),
	)
	switch d.entry.Key {
	case "workflow-templates":
		bs = append(bs,
			adv(groupAct, 74, "n", "new workflow", []string{"n"}, d.newFromTemplate, func() bool { return loaded && writable(d.session) }),
			hid(d.newFromTemplate, func() bool { return !(loaded && writable(d.session)) }, "n"))
	case "ad":
		bs = append(bs, adv(groupNav, 74, "t", "translation rules", []string{"t"}, d.translationRules, func() bool { return loaded && d.id != "" }))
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
func (d *DetailScreen) Busy() bool { return d.loading || d.assocLoading || d.deleting }

// SafeToLeave is false only while a delete is in flight; leaving mid-read just
// drops the stale result.
func (d *DetailScreen) SafeToLeave() bool { return !d.deleting }

func (d *DetailScreen) renderFields() string {
	if d.data == nil {
		return ""
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(d.data, &obj); err != nil {
		return style.Error.Render("Failed to parse resource data")
	}

	// Determine which fields to show.
	var fieldNames []string
	if d.allFields {
		for k := range obj {
			fieldNames = append(fieldNames, k)
		}
		sort.Strings(fieldNames)
	} else {
		// Show default fields first, then remaining fields.
		seen := make(map[string]bool)
		for _, f := range d.entry.Schema.DefaultFields {
			if _, ok := obj[f]; ok {
				fieldNames = append(fieldNames, f)
				seen[f] = true
			}
		}
		// Add remaining fields.
		var remaining []string
		for k := range obj {
			if !seen[k] {
				remaining = append(remaining, k)
			}
		}
		sort.Strings(remaining)
		fieldNames = append(fieldNames, remaining...)
	}

	var sb strings.Builder
	maxKeyLen := 0
	for _, k := range fieldNames {
		if len(k) > maxKeyLen {
			maxKeyLen = len(k)
		}
	}

	for _, k := range fieldNames {
		v := obj[k]
		keyStr := style.FieldKey.Render(fmt.Sprintf("%-*s", maxKeyLen, k))
		val := formatDetailValue(v)
		sb.WriteString(keyStr + "  " + style.FieldValue.Render(val) + "\n")
	}

	return sb.String()
}

// formatDetailValue formats a JSON value for the detail view.
func formatDetailValue(v json.RawMessage) string {
	if len(v) == 0 || string(v) == "null" {
		return "-"
	}

	// Try string.
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}

	// Try bool.
	var b bool
	if err := json.Unmarshal(v, &b); err == nil {
		if b {
			return "true"
		}
		return "false"
	}

	// Try number.
	var n json.Number
	if err := json.Unmarshal(v, &n); err == nil {
		return n.String()
	}

	// Complex value — pretty print.
	var pretty json.RawMessage
	if err := json.Unmarshal(v, &pretty); err == nil {
		formatted, err := json.MarshalIndent(pretty, "  ", "  ")
		if err == nil {
			return string(formatted)
		}
	}

	return string(v)
}

func (d *DetailScreen) writeBlocked(err error) tea.Cmd {
	return writeBlockedFlash(d.session, err.Error())
}

// Confirming reports a delete or export prompt, which owns the next key.
func (d *DetailScreen) Confirming() bool { return d.confirming || d.exporting }

// TextInputActive is true while the delete prompt takes a typed name, so q and
// ? are part of the name rather than quit and help.
func (d *DetailScreen) TextInputActive() bool { return d.confirming && d.needsTypedName() }

func (d *DetailScreen) needsTypedName() bool {
	return (d.entry.Key == "users" || d.entry.Key == "devices") && !d.deleteTyped
}

// executeDelete sends the async delete command via the fetcher.
func (d *DetailScreen) executeDelete() tea.Cmd {
	if !d.confirming || d.deletePlan == nil || ((d.entry.Key == "users" || d.entry.Key == "devices") && !d.deleteTyped) {
		return nil
	}
	a := *d.deletePlan
	d.confirming = false
	d.deletePlan = nil
	// The reviewed target is authoritative: refuse if the screen now points elsewhere.
	if len(a.Targets) != 1 || a.Targets[0] != d.id {
		return d.writeBlocked(fmt.Errorf("delete target changed after review; press D to plan again"))
	}
	auth, err := d.session.Authorize(a)
	if err != nil {
		return d.writeBlocked(err)
	}
	d.deleteGen = fetch.NextGeneration()
	d.deleting = true
	gen := d.deleteGen
	s := d.session
	guard := func() error { return auth.Consume(s, a) }
	switch d.entry.ClientType {
	case tui.ClientV1:
		return d.fetcher.DeleteV1(d.entry.Key, d.entry.ListEndpoint, a.Targets[0], gen, guard)
	case tui.ClientV2:
		return d.fetcher.DeleteV2(d.entry.Key, d.entry.ListEndpoint, a.Targets[0], gen, guard)
	default:
		return nil
	}
}

func (d *DetailScreen) handleExportKey(msg tea.KeyMsg) tea.Cmd {
	d.exporting = false
	switch msg.String() {
	case "j":
		flash, err := exportSingleToClipboard(d.data)
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	case "J":
		flash, err := exportSingleToFile(d.data, d.entry.Key, "json")
		if err != nil {
			return func() tea.Msg { return tui.FlashMsg{Text: "Export error: " + err.Error()} }
		}
		return func() tea.Msg { return tui.FlashMsg{Text: flash} }
	}
	return nil
}

func (d *DetailScreen) handleAssocKeys(msg tea.KeyMsg) tea.Cmd {
	switch {
	case key.Matches(msg, tui.NavKeyMap.Up):
		d.assocTable.MoveCursor(-1)
	case key.Matches(msg, tui.NavKeyMap.Down):
		d.assocTable.MoveCursor(1)
	case key.Matches(msg, tui.NavKeyMap.Top):
		d.assocTable.GoToTop()
	case key.Matches(msg, tui.NavKeyMap.Bottom):
		d.assocTable.GoToBottom()
	}
	return nil
}

// openAssocDetail navigates from an association row to that resource's detail screen.
func (d *DetailScreen) openAssocDetail() tea.Cmd {
	row := d.assocTable.SelectedRow()
	if row == nil {
		return nil
	}

	assocID := component.ExtractID(row, "id")
	if assocID == "" {
		return nil
	}

	assocType := component.ExtractName(row, "type")
	registryKey := tui.RegistryKeyForGraphType(assocType)
	if registryKey == "" {
		return nil
	}

	targetEntry, ok := tui.RegistryByKey()[registryKey]
	if !ok {
		return nil
	}

	return func() tea.Msg {
		return tui.PushScreenMsg{
			Screen: NewDetailScreen(targetEntry, assocID, ""),
		}
	}
}

// resolveAssocNames builds name-resolution requests for association rows with unknown names.
func (d *DetailScreen) resolveAssocNames() tea.Cmd {
	rows := d.assocTable.Rows
	if len(rows) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var reqs []fetch.AssocNameReq
	registry := tui.RegistryByKey()

	for _, row := range rows {
		id := component.ExtractID(row, "id")
		typ := component.ExtractName(row, "type")
		if id == "" || typ == "" || seen[id] || d.assocNames[id] != "" {
			continue
		}
		seen[id] = true

		regKey := tui.RegistryKeyForGraphType(typ)
		entry, ok := registry[regKey]
		if !ok || entry.Schema.NameField == "" {
			continue
		}

		reqs = append(reqs, fetch.AssocNameReq{
			ID:        id,
			V1:        entry.ClientType == tui.ClientV1,
			Endpoint:  entry.ListEndpoint,
			NameField: entry.Schema.NameField,
		})
	}

	if len(reqs) == 0 {
		return nil
	}
	return d.fetcher.ResolveAssocNames(reqs, d.assocGen)
}

// enrichAssocRows injects resolved names into the current association table rows.
func (d *DetailScreen) enrichAssocRows() {
	hasName := false
	enriched := make([]json.RawMessage, len(d.assocTable.Rows))
	for i, row := range d.assocTable.Rows {
		id := component.ExtractID(row, "id")
		name, ok := d.assocNames[id]
		if !ok || name == "" {
			enriched[i] = row
			continue
		}
		hasName = true
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(row, &obj); err != nil {
			enriched[i] = row
			continue
		}
		nameBytes, _ := json.Marshal(name)
		obj["name"] = nameBytes
		enriched[i], _ = json.Marshal(obj)
	}
	d.assocTable.Rows = enriched
	if hasName {
		d.assocTable.Columns = []string{"type", "name", "id"}
	} else {
		d.assocTable.Columns = []string{"type", "id"}
	}
}

func (d *DetailScreen) cycleTarget(delta int) tea.Cmd {
	if len(d.assocTargets) == 0 {
		return nil
	}
	d.assocTargetIdx += delta
	if d.assocTargetIdx < 0 {
		d.assocTargetIdx = len(d.assocTargets) - 1
	}
	if d.assocTargetIdx >= len(d.assocTargets) {
		d.assocTargetIdx = 0
	}
	return d.fetchAssocIfNeeded()
}

func (d *DetailScreen) fetchAssocIfNeeded() tea.Cmd {
	if len(d.assocTargets) == 0 {
		return nil
	}
	target := d.assocTargets[d.assocTargetIdx]
	if data, ok := d.assocData[target]; ok {
		d.assocTable.Rows = data
		d.assocTable.Cursor = 0
		d.assocTable.Offset = 0
		d.assocErr = ""
		d.enrichAssocRows()
		return nil
	}
	return d.fetchAssoc()
}

func (d *DetailScreen) fetchAssoc() tea.Cmd {
	if len(d.assocTargets) == 0 || d.entry.GraphSourceType == "" {
		return nil
	}
	target := d.assocTargets[d.assocTargetIdx]
	graphEP := tui.GraphEndpoint(d.entry.GraphSourceType)
	if graphEP == "" {
		return nil
	}
	d.assocLoading = true
	d.assocErr = ""
	d.assocGen = fetch.NextGeneration()
	gen := d.assocGen

	// Group members use dedicated membership endpoints, not graph associations.
	memberTarget := tui.MembershipTarget(d.entry.GraphSourceType)
	if memberTarget != "" && target == memberTarget {
		memberEP := tui.MembershipEndpoint(d.entry.GraphSourceType)
		return tea.Batch(
			d.spinner.Tick,
			d.fetcher.FetchMembership(d.entry.Key, memberEP, d.id, memberTarget, gen),
		)
	}

	// Non-group resources use /memberof to discover parent groups (e.g. user→user_group).
	// The V2 graph associations API does not support these target types.
	memberOfTarget := tui.MemberOfTarget(d.entry.GraphSourceType)
	if memberOfTarget != "" && target == memberOfTarget {
		return tea.Batch(
			d.spinner.Tick,
			d.fetcher.FetchMemberOf(d.entry.Key, graphEP, d.id, target, gen),
		)
	}

	return tea.Batch(
		d.spinner.Tick,
		d.fetcher.FetchAssociations(d.entry.Key, graphEP, d.id, target, gen),
	)
}

// HelpKeys is the footer projection of Bindings ("key:action" pairs).
func (d *DetailScreen) HelpKeys() string { return hints(d.Bindings()) }

func (d *DetailScreen) View() string {
	var sb strings.Builder

	title := d.entry.DisplayName
	if d.name != "" {
		title += " / " + d.name
	} else {
		title += " / " + d.id
	}
	sb.WriteString(style.Subtitle.Render(title))
	sb.WriteString("\n")
	sb.WriteString("\n")

	if d.loading {
		sb.WriteString(d.spinner.View())
		sb.WriteString(" Loading...")
		sb.WriteString("\n")
		return sb.String()
	}

	if d.err != "" {
		sb.WriteString(style.Error.Render("Error: " + d.err))
		sb.WriteString("\n")
		return sb.String()
	}

	if d.data == nil {
		sb.WriteString(style.DimRow.Render("  No data"))
		sb.WriteString("\n")
		return sb.String()
	}

	// Show tab header if associations are available.
	if len(d.assocTargets) > 0 {
		fieldsTab := " Fields "
		assocTab := " Associations "
		if d.activeTab == 0 {
			fieldsTab = style.BreadcrumbActive.Render("[Fields]")
			assocTab = style.Breadcrumb.Render(" Associations ")
		} else {
			fieldsTab = style.Breadcrumb.Render(" Fields ")
			assocTab = style.BreadcrumbActive.Render("[Associations]")
		}
		sb.WriteString(fieldsTab + "  " + assocTab)
		sb.WriteString("\n\n")
	}

	if d.activeTab == 0 {
		if d.ready {
			d.viewport.Height = d.height - 5
			if len(d.assocTargets) > 0 {
				d.viewport.Height -= 2
			}
			if d.Confirming() {
				d.viewport.Height -= 2
			}
			if d.viewport.Height < 1 {
				d.viewport.Height = 1
			}
			sb.WriteString(d.viewport.View())
			sb.WriteString("\n")
		} else {
			sb.WriteString(d.renderFields())
		}
	} else {
		sb.WriteString(d.renderAssociations())
	}

	if d.confirming {
		label := d.deleteLabel()
		prompt := fmt.Sprintf("Delete %q? y: confirm  esc: cancel", label)
		if d.needsTypedName() {
			prompt = fmt.Sprintf("Delete %q: type name and enter: %s", label, d.deleteInput)
		}
		sb.WriteString(style.Error.Render(prompt))
		sb.WriteString("\n")
	} else if d.exporting {
		sb.WriteString(style.Help.Render("Export: [j]son clipboard  [J]son file  [esc] cancel"))
		sb.WriteString("\n")
	}

	return sb.String()
}

func (d *DetailScreen) renderAssociations() string {
	var sb strings.Builder

	// Target type selector.
	for i, target := range d.assocTargets {
		label := tui.AssocTargetLabel(target)
		if i == d.assocTargetIdx {
			label = style.FilterChip.Render(label)
		} else {
			label = style.DimRow.Render(label)
		}
		sb.WriteString(label + "  ")
	}
	sb.WriteString("\n")
	sb.WriteString(style.Help.Render("h/l: change target type"))
	sb.WriteString("\n\n")

	if d.assocLoading {
		sb.WriteString(d.spinner.View())
		sb.WriteString(" Loading associations...")
		sb.WriteString("\n")
		return sb.String()
	}

	if d.assocErr != "" {
		sb.WriteString(style.Error.Render("Error: " + d.assocErr))
		sb.WriteString("\n")
		return sb.String()
	}

	if len(d.assocTable.Rows) == 0 {
		sb.WriteString(style.DimRow.Render("  No associations"))
		sb.WriteString("\n")
		return sb.String()
	}

	d.assocTable.Width = d.width
	d.assocTable.Height = d.height - 14
	if d.Confirming() {
		d.assocTable.Height -= 2
	}
	sb.WriteString(d.assocTable.View())
	sb.WriteString("\n")

	return sb.String()
}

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
