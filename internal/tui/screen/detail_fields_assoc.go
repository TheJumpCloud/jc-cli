package screen

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The Associations tab. Rows are graph relationships; each shows the other
// object's name first and its ID second. A relationship whose name could not
// be resolved says so instead of showing a blank, and a tab with no rows says
// that there is no relationship: these are different facts.

func rawString(r json.RawMessage) string {
	var s string
	_ = json.Unmarshal(r, &s)
	return s
}

func (d *DetailScreen) assocSpecs() []component.Column {
	return []component.Column{
		{Key: "_label", Title: "Name", MinWidth: 12, Flex: 2},
		{Key: "type", Title: "Type", MinWidth: 8, Renderer: func(r json.RawMessage) string { return tui.AssocTargetLabel(rawString(r)) }},
		{Key: "id", Title: "ID", MinWidth: 8, Flex: 1, Renderer: func(r json.RawMessage) string {
			if s := rawString(r); s != "" {
				return s
			}
			return "(missing id)"
		}},
	}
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
	registryKey := tui.RegistryKeyForGraphType(component.ExtractName(row, "type"))
	if registryKey == "" {
		return nil
	}
	targetEntry, ok := tui.RegistryByKey()[registryKey]
	if !ok {
		return nil
	}
	name := component.ExtractName(row, "name")
	return func() tea.Msg {
		next := NewDetailScreen(targetEntry, assocID, name)
		next.SetDirect() // reached from another object: the trail needs the type
		return tui.PushScreenMsg{Screen: next}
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

// enrichAssocRows injects each row's resolved name (when known) and its display
// label: the name, or why there is none.
func (d *DetailScreen) enrichAssocRows() {
	enriched := make([]json.RawMessage, len(d.assocTable.Rows))
	for i, row := range d.assocTable.Rows {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(row, &obj); err != nil {
			enriched[i] = row
			continue
		}
		id := component.ExtractID(row, "id")
		name := d.assocNames[id]
		if name == "" {
			name = component.ExtractName(row, "name")
		}
		label := name
		switch {
		case name != "":
			obj["name"], _ = json.Marshal(name)
		case id == "":
			label = "(no id)"
		case d.namesPending:
			label = "(resolving name)"
		default:
			label = "(name unavailable)"
		}
		obj["_label"], _ = json.Marshal(label)
		enriched[i], _ = json.Marshal(obj)
	}
	d.assocTable.Rows = enriched
	d.assocTable.Revision++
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
		d.assocErr, d.assocErrV, d.assocLoading = "", nil, false
		d.assocGen = fetch.NextGeneration() // a late reply for the previous target must not land here
		cmd := d.resolveAssocNames()
		d.namesPending = cmd != nil
		d.enrichAssocRows()
		return cmd
	}
	// Nothing for this target yet: do not show the previous target's rows.
	d.assocTable.Rows = nil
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
	d.assocErr, d.assocErrV = "", nil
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

// targetLine is the target-type selector, windowed around the active type so
// it never exceeds w cells. Types already loaded show their count.
func (d *DetailScreen) targetLine(w int) string {
	n := len(d.assocTargets)
	chips := make([]string, n)
	for i, t := range d.assocTargets {
		l := tui.AssocTargetLabel(t)
		if rows, ok := d.assocData[t]; ok {
			l += fmt.Sprintf(" (%d)", len(rows))
		}
		if i == d.assocTargetIdx {
			l = "[" + l + "]"
		}
		chips[i] = l
	}
	room := w - 4 // the "<" and ">" overflow markers
	lo, hi := d.assocTargetIdx, d.assocTargetIdx
	used := lipgloss.Width(chips[lo])
	for {
		grew := false
		if lo > 0 && used+2+lipgloss.Width(chips[lo-1]) <= room {
			lo--
			used += 2 + lipgloss.Width(chips[lo])
			grew = true
		}
		if hi < n-1 && used+2+lipgloss.Width(chips[hi+1]) <= room {
			hi++
			used += 2 + lipgloss.Width(chips[hi])
			grew = true
		}
		if !grew {
			break
		}
	}
	var sb strings.Builder
	sb.WriteString("  ")
	if lo > 0 {
		sb.Reset()
		sb.WriteString("< ")
	}
	for i := lo; i <= hi; i++ {
		if i > lo {
			sb.WriteString("  ")
		}
		if i == d.assocTargetIdx {
			sb.WriteString(style.Focus.Render(chips[i]))
		} else {
			sb.WriteString(style.DimRow.Render(chips[i]))
		}
	}
	if hi < n-1 {
		sb.WriteString(" >")
	}
	return cellTrunc(sb.String(), w)
}

// assocBody is the Associations tab inside w x avail cells (avail 0: unknown).
func (d *DetailScreen) assocBody(w, avail int) []string {
	out := []string{d.targetLine(w)}
	ch := 0
	if avail > 0 {
		ch = max(avail-1, 1)
	}
	panel := ch
	if panel == 0 {
		panel = 8
	}
	target := ""
	if len(d.assocTargets) > 0 {
		target = d.assocTargets[d.assocTargetIdx]
	}
	switch {
	case d.assocLoading:
		return append(out, component.Loading{Width: w, Height: panel, Noun: strings.ToLower(tui.AssocTargetLabel(target)),
			Now: d.now, Frame: d.frame, Plain: style.Plain()}.View())
	case d.assocErrV != nil || d.assocErr != "":
		err := d.assocErrV
		if err == nil {
			err = fmt.Errorf("%s", d.assocErr)
		}
		return append(out, component.ErrorPanel{Width: w, Height: panel, Err: err, Actions: d.panelActions(), Plain: style.Plain()}.View())
	case len(d.assocTable.Rows) == 0:
		return append(out, component.Empty{Width: w, Height: panel, Noun: "associated " + strings.ToLower(tui.AssocTargetLabel(target)),
			Plain: style.Plain()}.View())
	}
	d.assocTable.Width = w
	d.assocTable.Height = 0
	if ch > 0 {
		d.assocTable.Height = max(ch-lipgloss.Height(style.TableHeader.Render("x")), 1)
	}
	return append(out, strings.Split(d.assocTable.View(), "\n")...)
}
