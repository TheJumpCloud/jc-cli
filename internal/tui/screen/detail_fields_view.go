package screen

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
)

// View composes header, banners, tabs and body into at most d.height lines.
// Every size is measured: the body gets what the chrome leaves, and the
// delete plan and export chooser are always inside the frame.
func (d *DetailScreen) View() string {
	w := d.width
	if w <= 0 {
		w = 80
	}
	if d.data == nil {
		return d.stateView(w, d.height)
	}
	top := d.headerLines(w)
	top = append(top, d.bannerLines(w)...)
	var bottom []string
	if d.exporting {
		bottom = append(bottom, style.Help.Render(cellTrunc("Export: [j]son clipboard  [J]son file  [esc] cancel", w)))
	}
	if d.chooser != nil {
		return d.chooserView(top, w)
	}
	if d.confirming && d.confirm != nil {
		top = append(top, style.Error.Render(cellTrunc(d.confirmCaption, w)))
		h := 16
		if d.height > 0 {
			h = max(d.height-len(top), 1)
		}
		d.confirm.SetSize(w, h)
		return strings.Join(append(top, d.confirm.View()), "\n")
	}
	tabs := d.tabLines(w)
	avail := 0 // 0: height unknown, do not clamp
	if d.height > 0 {
		avail = max(d.height-len(top)-len(tabs)-len(bottom), 1)
	}
	var body []string
	if d.activeTab == 1 {
		body = d.assocBody(w, avail)
	} else {
		body = d.fieldsBody(w, avail)
	}
	lines := append(append(append(top, tabs...), body...), bottom...)
	return strings.Join(lines, "\n")
}

func (d *DetailScreen) panelActions() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "retry")),
		key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	}
}

func (d *DetailScreen) isNotFound(err error) bool {
	var ae *api.APIError
	return errors.As(err, &ae) && ae.StatusCode == http.StatusNotFound
}

// stateView is the whole body while there is no record to show: loading, the
// error with its next step, or an honest empty state.
func (d *DetailScreen) stateView(w, h int) string {
	if h <= 0 {
		h = 12
	}
	noun := strings.ToLower(d.kind())
	switch {
	case d.loading:
		return component.Loading{Width: w, Height: h, Noun: noun, Started: d.loadStarted, Now: d.now, Frame: d.frame,
			Actions: d.panelActions()[1:], Plain: style.Plain()}.View()
	case d.loadErr != nil:
		host, region := "", ""
		if d.session != nil {
			region = d.session.Hosts().Region
		}
		note := ""
		if d.isNotFound(d.loadErr) {
			note = "The " + noun + " may have been deleted since it was listed."
			h--
		}
		panel := component.ErrorPanel{Width: w, Height: h, Err: d.loadErr, Host: host, Region: region,
			Actions: d.panelActions(), Plain: style.Plain()}.View()
		if note != "" {
			panel += "\n" + style.DimRow.Render(cellTrunc(note, w))
		}
		return panel
	}
	return component.Empty{Width: w, Height: h, Noun: noun + " details", Actions: d.panelActions()[:1], Plain: style.Plain()}.View()
}

// errSummary is the cause of a failed refresh without any server text.
func errSummary(err error) string {
	var ae *api.APIError
	var fe *fetch.FetchError
	switch {
	case errors.As(err, &ae):
		return fmt.Sprintf("HTTP %d", ae.StatusCode)
	case errors.As(err, &fe) && fe.Kind == fetch.ErrorTimeout:
		return "timed out"
	case errors.As(err, &fe) && fe.Kind == fetch.ErrorRateLimit:
		return "rate limited"
	}
	return "request failed"
}

// headerLines is the compact header: name and type, then ID, status and age.
func (d *DetailScreen) headerLines(w int) []string {
	name := safe(d.name)
	nameStyle := style.Subtitle
	if name == "" {
		name, nameStyle = "(no name)", style.DimRow
	}
	kind := "(" + strings.ToLower(d.kind()) + ")"
	nameW := max(w-lipgloss.Width(kind)-1, 1)
	out := []string{nameStyle.Render(cellTrunc(name, nameW)) + " " + style.DimRow.Render(kind)}

	segs := []string{style.Label.Render("ID") + " " + style.FieldValue.Render(safe(d.id))}
	if st := statusOf(d.entry.Key, d.data); st != "" {
		segs = append(segs, style.Label.Render("Status")+" "+style.FieldValue.Render(st))
	}
	if !d.fetchedAt.IsZero() {
		segs = append(segs, style.DimRow.Render("updated "+relTime(d.now(), d.fetchedAt)))
	}
	if d.session != nil && d.session.Role() != "" {
		segs = append(segs, style.DimRow.Render("read-only"))
	}
	// A long ID wraps rather than being cut: it is the one thing the operator may need whole.
	wrapped := flowSegments(segs, w)
	if len(wrapped) > 3 {
		wrapped = wrapped[:3]
	}
	return append(out, wrapped...)
}

// bannerLines report a failed refresh, a refresh in progress or a failed action
// above the data they concern.
func (d *DetailScreen) bannerLines(w int) []string {
	var out []string
	age := ""
	if !d.fetchedAt.IsZero() {
		age = " from " + relTime(d.now(), d.fetchedAt)
	}
	switch {
	case d.staleErr != nil:
		out = append(out, style.Error.Render(cellTrunc(fmt.Sprintf("Refresh failed (%s); showing data%s. r: retry", errSummary(d.staleErr), age), w)))
	case d.refreshing:
		out = append(out, style.DimRow.Render(cellTrunc("Showing cached data"+age+"; refreshing", w)))
	}
	switch {
	case d.actRunning:
		out = append(out, style.DimRow.Render(cellTrunc(safe(d.actLabel)+": sending to JumpCloud, wait for the result", w)))
	case d.actPreviewing:
		out = append(out, style.DimRow.Render(cellTrunc(safe(d.actLabel)+": preparing the review", w)))
	}
	if d.err != "" {
		what := d.errWhat
		if what == "" {
			what = "Delete failed"
		}
		out = append(out, style.Error.Render(cellTrunc(safe(what)+": "+safe(d.err), w)))
	}
	return out
}

// assocTotal is the association count when every target type is known, else -1:
// a partial sum would be a wrong count.
func (d *DetailScreen) assocTotal() int {
	total := 0
	for _, t := range d.assocTargets {
		rows, ok := d.assocData[t]
		if !ok {
			return -1
		}
		total += len(rows)
	}
	return total
}

// tabLines is the tab row and its underline; the active tab's underline is
// heavier, so the tab is identifiable without color.
func (d *DetailScreen) tabLines(w int) []string {
	if len(d.assocTargets) == 0 {
		return nil
	}
	assoc := "Associations"
	if n := d.assocTotal(); n >= 0 {
		assoc += fmt.Sprintf(" (%d)", n)
	}
	heavy, light := "\u2550", "\u2500"
	if style.Glyphs().Focus == ">" {
		heavy, light = "=", "-"
	}
	var labels, rule strings.Builder
	for i, l := range []string{"Fields", assoc} {
		if i > 0 {
			labels.WriteString("  ")
			rule.WriteString("  ")
		}
		if i == d.activeTab {
			labels.WriteString(style.BreadcrumbActive.Underline(true).Render(l))
			rule.WriteString(strings.Repeat(heavy, lipgloss.Width(l)))
		} else {
			labels.WriteString(style.Breadcrumb.Render(l))
			rule.WriteString(strings.Repeat(light, lipgloss.Width(l)))
		}
	}
	return []string{cellTrunc(labels.String(), w), cellTrunc(rule.String(), w)}
}

// fieldsBody is the Fields tab: sections, scrolled when they exceed avail.
func (d *DetailScreen) fieldsBody(w, avail int) []string {
	secs, _, err := buildFields(d.entry.Key, d.entry.Schema, d.id, d.data, d.allFields, d.now())
	if err != nil {
		return []string{style.Error.Render("Failed to parse resource data")}
	}
	if len(secs) == 0 {
		h := avail
		if h <= 0 {
			h = 6
		}
		return []string{component.Empty{Width: w, Height: h, Noun: "fields", Plain: style.Plain()}.View()}
	}
	lines := renderSections(secs, w)
	if avail <= 0 || len(lines) <= avail {
		return lines
	}
	d.viewport.Width, d.viewport.Height = w, avail-1
	d.viewport.SetContent(strings.Join(lines, "\n"))
	top := d.viewport.YOffset
	pos := fmt.Sprintf("lines %d-%d of %d  j/k: scroll", top+1, min(top+d.viewport.Height, len(lines)), len(lines))
	return append(strings.Split(d.viewport.View(), "\n"), style.DimRow.Render(cellTrunc(pos, w)))
}

// flowSegments packs segments onto lines of at most w cells without splitting
// a segment unless it alone is wider than w.
func flowSegments(segs []string, w int) []string {
	var lines []string
	cur := ""
	for _, s := range segs {
		switch {
		case cur == "":
			cur = s
		case lipgloss.Width(cur)+2+lipgloss.Width(s) <= w:
			cur += "  " + s
		default:
			lines = append(lines, cur)
			cur = s
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	var out []string
	for _, l := range lines {
		out = append(out, wrapCells(l, w)...)
	}
	return out
}
