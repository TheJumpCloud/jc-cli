package screen

import (
	"fmt"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The persistence seams, replaceable in tests. Typed pins (any kind, any
// order) go through pinLoader and pinSaver. Toggling a resource pin goes
// through bookmarkSaver (config.SetTUIBookmarks), which keeps stored order and
// the other pins as they are; bookmarkLoader is the legacy list Home falls
// back to when the stored pins cannot be read.
var (
	bookmarkLoader = func() []string { return config.TUIBookmarks() }
	bookmarkSaver  = func(keys []string) error { return config.SetTUIBookmarks(keys) }
	pinLoader      = func(scope config.PinScope) ([]config.Pin, error) { return config.LoadPins(scope) }
	pinSaver       = func(scope config.PinScope, pins []config.Pin) error { return config.SavePins(scope, pins) }
	pinWarnings    = config.LegacyBookmarkWarnings
)

// pinScope is the session a pin belongs to. Without a profile and region only
// resource pins are visible, because those are the only ones that are global.
func pinScope(s *session.Session) config.PinScope {
	if s == nil || s.Profile() == "" || s.Hosts().Region == "" {
		return config.PinScope{}
	}
	return config.PinScope{Profile: s.Profile(), OrgID: s.OrgID(), Region: s.Hosts().Region}
}

// loadPins reads the pins visible to the session. A pin of another scope is
// dropped even if the loader returned it. Unreadable pins fall back to the
// legacy bookmark list, read-only in effect (a save will fail and flash).
func (h *HomeScreen) loadPins() {
	scope := pinScope(h.session)
	focus := ""
	if h.pinCur >= 0 && h.pinCur < len(h.pins) {
		focus = h.pins[h.pinCur].ID
	}
	pins, err := pinLoader(scope)
	h.notice, h.noticeE = "", false
	if err != nil {
		pins = nil
		for _, k := range bookmarkLoader() {
			pins = append(pins, config.ResourcePin(k))
		}
		h.notice, h.noticeE = "Pins could not be read, showing bookmarks only: "+safe(err.Error()), true
	}
	h.pins = h.pins[:0:0]
	seen := map[string]bool{}
	for _, p := range pins {
		if (p.Kind != config.PinResource && p.Scope != scope) || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		h.pins = append(h.pins, p)
	}
	h.pinCur = 0
	for i, p := range h.pins {
		if p.ID == focus {
			h.pinCur = i
		}
	}
	if len(h.pins) == 0 {
		h.onPins = false
	}
}

// legacyNotice is the one-time info flash for legacy bookmarks that could not
// become pins. They are skipped, never deleted; jc doctor lists them too.
func legacyNotice() string {
	w := pinWarnings()
	if len(w) == 0 {
		return ""
	}
	text := safe(w[0])
	if len(w) > 1 {
		text += fmt.Sprintf(" (and %d more; see jc doctor)", len(w)-1)
	}
	return text
}

// pinIndex finds the resource pin for a registry key, or -1.
func (h *HomeScreen) pinIndex(key string) int {
	for i, p := range h.pins {
		if p.Kind == config.PinResource && p.Resource == key {
			return i
		}
	}
	return -1
}

func resourceKeys(pins []config.Pin) []string {
	var keys []string
	for _, p := range pins {
		if p.Kind == config.PinResource {
			keys = append(keys, p.Resource)
		}
	}
	return keys
}

func pinSaveFailed(err error) tea.Cmd {
	return flashCmd("Could not save pins: "+safe(err.Error()), component.Error)
}

// toggleEntryPin pins the entry's list, or unpins it when it is pinned.
func (h *HomeScreen) toggleEntryPin(e tui.ResourceEntry) tea.Cmd {
	if i := h.pinIndex(e.Key); i >= 0 {
		return h.removePin(i)
	}
	// Where SetTUIBookmarks puts a new resource pin: after the last one, else first.
	at := 0
	for i, p := range h.pins {
		if p.Kind == config.PinResource {
			at = i + 1
		}
	}
	next := append(append(append([]config.Pin(nil), h.pins[:at]...), config.ResourcePin(e.Key)), h.pins[at:]...)
	if err := bookmarkSaver(resourceKeys(next)); err != nil {
		return pinSaveFailed(err) // h.pins is untouched: the failed pin is not shown
	}
	h.pins = next
	return flashCmd("Pinned "+safe(e.DisplayName), component.Info)
}

func (h *HomeScreen) unpinFocused() tea.Cmd { return h.removePin(h.pinCur) }

func (h *HomeScreen) removePin(i int) tea.Cmd {
	if i < 0 || i >= len(h.pins) {
		return nil
	}
	p := h.pins[i]
	next := append(append([]config.Pin(nil), h.pins[:i]...), h.pins[i+1:]...)
	var err error
	if p.Kind == config.PinResource {
		err = bookmarkSaver(resourceKeys(next))
	} else {
		err = pinSaver(pinScope(h.session), next)
	}
	if err != nil {
		return pinSaveFailed(err)
	}
	h.pins = next
	h.pinCur = max(0, min(h.pinCur, len(next)-1))
	if len(next) == 0 {
		h.onPins = false
	}
	return flashCmd("Unpinned "+h.pinLabel(p), component.Info)
}

// movePin swaps the focused pin with its neighbour (dir -1 earlier, +1 later)
// and saves the whole order. A failed save leaves the order as it was.
func (h *HomeScreen) movePin(dir int) tea.Cmd {
	j := h.pinCur + dir
	if h.pinCur < 0 || h.pinCur >= len(h.pins) || j < 0 || j >= len(h.pins) {
		return nil
	}
	next := append([]config.Pin(nil), h.pins...)
	next[h.pinCur], next[j] = next[j], next[h.pinCur]
	if err := pinSaver(pinScope(h.session), next); err != nil {
		return pinSaveFailed(err)
	}
	moved := h.pinLabel(h.pins[h.pinCur])
	h.pins, h.pinCur = next, j
	word := "earlier"
	if dir > 0 {
		word = "later"
	}
	return flashCmd("Moved "+moved+" "+word, component.Info)
}

// pinLabel is the display text of a pin. Object and query labels come from
// tenant data, so they are sanitized here, once, for every use.
func (h *HomeScreen) pinLabel(p config.Pin) string {
	if p.Kind == config.PinResource {
		if e, ok := h.resolver.Entry(p.Resource); ok {
			return safe(e.DisplayName)
		}
		return safe(p.Resource)
	}
	if p.Label != "" {
		return safe(p.Label)
	}
	return safe(p.Resource)
}

// describePin is the description line for a focused pin.
func (h *HomeScreen) describePin(p config.Pin) string {
	e, known := h.resolver.Entry(p.Resource)
	name := safe(p.Resource)
	if known {
		name = safe(e.DisplayName)
	}
	var text string
	switch p.Kind {
	case config.PinObject:
		noun := "object"
		if known {
			noun = e.SingularName()
		}
		text = fmt.Sprintf("Pinned %s %q (ID %s).", noun, h.pinLabel(p), safe(p.ObjectID))
	case config.PinQuery:
		var parts []string
		if p.Search != "" {
			parts = append(parts, "search "+safe(p.Search))
		}
		for _, f := range p.Filters {
			parts = append(parts, safe(f.Field)+" "+safe(f.Op)+" "+safe(f.Value))
		}
		if p.Sort != "" {
			parts = append(parts, "sort "+safe(p.Sort))
		}
		text = fmt.Sprintf("Pinned query on %s: %s.", name, strings.Join(parts, ", "))
	default:
		text = "Pinned list: " + name + "."
	}
	if !known {
		text += " No longer in the registry."
	}
	return text
}

// pinnedRow is the one-line Pinned row. It scrolls to keep the focused pin in
// view and says how many are off the right edge.
func (h *HomeScreen) pinnedRow(w int) string {
	const chipMax = 24
	title := homeCategory.Render("Pinned")
	chips := make([]string, len(h.pins))
	for i, p := range h.pins {
		chips[i] = ellipsize(h.pinLabel(p), chipMax)
	}
	avail := w - lipgloss.Width("Pinned") - 2
	width := func(i int) int { return 2 + lipgloss.Width(chips[i]) + 1 } // gutter, name, gap
	start := 0
	for start < h.pinCur {
		used := 0
		for i := start; i <= h.pinCur; i++ {
			used += width(i)
		}
		if used <= avail-4 {
			break
		}
		start++
	}
	var sb strings.Builder
	if start > 0 {
		sb.WriteString(style.Hint.Render(ellipsis() + " "))
	}
	used, shown := 0, start
	for i := start; i < len(chips); i++ {
		if used+width(i) > avail-4 && i > h.pinCur {
			break
		}
		used += width(i)
		if h.onPins && i == h.pinCur {
			sb.WriteString(style.SelectedRow.Render("> " + chips[i]))
		} else {
			sb.WriteString(style.ResourceName.Render("  " + chips[i]))
		}
		sb.WriteString(" ")
		shown = i + 1
	}
	if shown < len(chips) {
		sb.WriteString(style.Hint.Render(fmt.Sprintf("+%d", len(chips)-shown)))
	}
	return title + "  " + strings.TrimRight(sb.String(), " ")
}
