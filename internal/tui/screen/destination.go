package screen

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// Destination is a typed place in the TUI: a registry entry, one object in it,
// or a list with a query applied. Home, sub-menus, pins, the dashboard and the
// command palette all open one through a DestinationResolver, so there is a
// single route table (the registry) and a single set of screen constructors.
//
// Resource is a registry key, top-level or a sub-menu child. ID opens the
// object's detail screen (Label is only its display name). Query/Sort/Filters
// open the entry's list with that query applied before the first fetch.
// InsightsScope is carried for the Insights form; the form consumes it.
type Destination struct {
	session.Destination
	Label   string
	Filters []config.PinFilter
}

// ErrUnknownDestination means the registry has no entry for the key.
var ErrUnknownDestination = errors.New("unknown destination")

// EntryDestination is the plain "open this registry entry" destination.
func EntryDestination(e tui.ResourceEntry) Destination {
	return Destination{Destination: session.Destination{Resource: e.Key}}
}

// FromSession converts the session package's destination value. Its Query is
// either a search term written "~term" or one filter expression ("os=macOS").
func FromSession(d session.Destination) (Destination, error) {
	out := Destination{Destination: d}
	q := strings.TrimSpace(d.Query)
	out.Query = ""
	switch {
	case q == "":
	case strings.HasPrefix(q, "~"):
		out.Query = strings.TrimSpace(q[1:])
	default:
		expr, err := filter.Parse(q)
		if err != nil {
			return Destination{}, err
		}
		out.Filters = []config.PinFilter{{Field: expr.Field, Op: expr.Operator, Value: expr.Value}}
	}
	return out, nil
}

func (d Destination) hasQuery() bool { return d.Query != "" || d.Sort != "" || len(d.Filters) > 0 }

// Validate checks the destination's own data. Query data goes through the
// same rules as a stored query pin (field names, operators, no credentials,
// no control characters), so a destination built by hand cannot carry what a
// pin could not.
func (d Destination) Validate() error {
	if d.Resource == "" {
		return errors.New("destination has no resource")
	}
	if d.ID != "" {
		if d.hasQuery() {
			return errors.New("a destination is an object or a query, not both")
		}
		if len(d.ID) > 256 || strings.ContainsFunc(d.ID, unicode.IsControl) {
			return errors.New("invalid object id")
		}
		return nil
	}
	if d.hasQuery() {
		return d.queryPin(config.PinScope{Profile: "-", Region: "-"}, "query").Validate()
	}
	return nil
}

func (d Destination) queryPin(scope config.PinScope, label string) config.Pin {
	return config.QueryPin(scope, d.Resource, label, d.Query, d.Filters, d.Sort)
}

// PinDestination is the destination a stored pin opens.
func PinDestination(p config.Pin) Destination {
	d := Destination{Destination: session.Destination{Resource: p.Resource}, Label: p.Label}
	switch p.Kind {
	case config.PinObject:
		d.ID = p.ObjectID
	case config.PinQuery:
		d.Query, d.Sort, d.Filters = p.Search, p.Sort, p.Filters
	}
	return d
}

// Pin is the pin that stores d for the session scope. A plain resource
// destination is global; an object or a query is scoped and needs a label.
func (d Destination) Pin(scope config.PinScope) (config.Pin, error) {
	if err := d.Validate(); err != nil {
		return config.Pin{}, err
	}
	var p config.Pin
	switch {
	case d.ID != "":
		p = config.ObjectPin(scope, d.Resource, d.ID, d.Label)
	case d.hasQuery():
		p = d.queryPin(scope, d.Label)
	default:
		p = config.ResourcePin(d.Resource)
	}
	return p, p.Validate()
}

// DestinationResolver turns destinations into screens over one registry. The
// registry is the only route table: nothing here keeps a second list of areas.
type DestinationResolver struct{ entries []tui.ResourceEntry }

// NewDestinationResolver resolves against entries and their sub-menu children.
func NewDestinationResolver(entries []tui.ResourceEntry) *DestinationResolver {
	return &DestinationResolver{entries: entries}
}

// ResolveDestination opens d against entries: the push command, or an error
// flash when d does not resolve. It is the one call every opener uses.
func ResolveDestination(entries []tui.ResourceEntry, d Destination) tea.Cmd {
	return NewDestinationResolver(entries).Open(d)
}

// Entry looks up a registry entry, sub-menu children included.
func (r *DestinationResolver) Entry(key string) (tui.ResourceEntry, bool) {
	return tui.FindEntry(r.entries, key)
}

// Open is the push command for d, or an error flash.
func (r *DestinationResolver) Open(d Destination) tea.Cmd {
	s, err := r.Screen(d)
	if err != nil {
		return flashCmd("Cannot open: "+safe(err.Error()), component.Error)
	}
	return func() tea.Msg { return tui.PushScreenMsg{Screen: s} }
}

// OpenEntry opens a registry entry the caller already holds, even one whose
// key the registry does not know (a test double).
func (r *DestinationResolver) OpenEntry(e tui.ResourceEntry) tea.Cmd {
	s := r.EntryScreen(e)
	return func() tea.Msg { return tui.PushScreenMsg{Screen: s} }
}

// OpenSession opens a destination in the session package's form.
func (r *DestinationResolver) OpenSession(d session.Destination) tea.Cmd {
	dest, err := FromSession(d)
	if err != nil {
		return flashCmd("Cannot open: "+safe(err.Error()), component.Error)
	}
	return r.Open(dest)
}

// Screen builds the screen for d without pushing it.
func (r *DestinationResolver) Screen(d Destination) (tui.Screen, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	e, ok := r.Entry(d.Resource)
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownDestination, safe(d.Resource))
	}
	if d.ID == "" && !d.hasQuery() {
		return r.EntryScreen(e), nil
	}
	if !browsable(e) {
		return nil, fmt.Errorf("%s has no list to open an object or query in", safe(e.DisplayName))
	}
	if d.ID != "" {
		return NewDetailScreen(e, d.ID, safe(d.Label)), nil
	}
	l := NewListScreen(e)
	if err := applyListQuery(l, d); err != nil {
		return nil, err
	}
	return l, nil
}

// EntryScreen is the screen an entry opens. Sub-menus and bespoke areas come
// first, then the generic list.
func (r *DestinationResolver) EntryScreen(e tui.ResourceEntry) tui.Screen {
	if len(e.SubMenu) > 0 {
		return NewSubMenuScreen(e.DisplayName, e.SubMenu)
	}
	if mk, ok := bespokeScreens[e.Key]; ok {
		return mk(e)
	}
	return NewListScreen(e)
}

// bespokeScreens are the areas with a screen of their own, by registry key. A
// key here must exist in the registry (registry_reachability_test enforces it).
var bespokeScreens = map[string]func(tui.ResourceEntry) tui.Screen{
	"system-insights":             func(e tui.ResourceEntry) tui.Screen { return NewTablePickerScreen(e, tui.SystemInsightsTables) },
	"insights":                    func(e tui.ResourceEntry) tui.Screen { return NewInsightsFormScreen(e) },
	"recipes":                     func(tui.ResourceEntry) tui.Screen { return NewRecipeListScreen() },
	"apple-mdm-payloads":          func(tui.ResourceEntry) tui.Screen { return NewAppleMDMPayloadsListScreen() },
	"apple-mdm-custom-policies":   func(tui.ResourceEntry) tui.Screen { return NewAppleMDMPoliciesListScreen() },
	"windows-mdm-csp":             func(tui.ResourceEntry) tui.Screen { return NewWindowsMDMCSPListScreen() },
	"windows-mdm-registry":        func(tui.ResourceEntry) tui.Screen { return NewWindowsMDMRegistryFormScreen() },
	"windows-mdm-custom-policies": func(tui.ResourceEntry) tui.Screen { return NewWindowsMDMPoliciesListScreen() },
	"bundles":                     func(tui.ResourceEntry) tui.Screen { return NewBundlesListScreen() },
	"directories":                 func(tui.ResourceEntry) tui.Screen { return NewDirectoriesListScreen() },
	"password-policies":           func(tui.ResourceEntry) tui.Screen { return NewPasswordPolicyScreen() },
	"patch-management":            func(tui.ResourceEntry) tui.Screen { return NewPatchPoliciesListScreen() },
	"device-settings":             func(tui.ResourceEntry) tui.Screen { return NewDeviceSettingsScreen() },
	"mfa-overview":                func(tui.ResourceEntry) tui.Screen { return NewMFAOverviewScreen() },
}

// browsable reports whether e opens the generic list, which is where an object
// or a query can be applied.
func browsable(e tui.ResourceEntry) bool {
	if len(e.SubMenu) > 0 {
		return false
	}
	_, bespoke := bespokeScreens[e.Key]
	return !bespoke
}

// applyListQuery presets a list's query before it mounts, so its first fetch
// already carries it. It goes through the list's own filter bar (the same
// parser a typed filter uses) and sort fields.
// shortcut: this depends on the filter bar's text syntax, so a value holding
// "=", "<" or ">" cannot round-trip and is refused. Replace with a list
// constructor that takes a query (T-4.2) when it lands.
func applyListQuery(l *ListScreen, d Destination) error {
	fb := &l.filterBar
	typed := func(text string) {
		fb.Focus()
		*fb, _ = fb.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
		*fb, _ = fb.Update(tea.KeyMsg{Type: tea.KeyEnter})
		fb.Blur()
	}
	for _, f := range d.Filters {
		typed(f.Field + ":" + f.Op + ":" + f.Value)
	}
	if d.Query != "" {
		typed("~" + d.Query)
	}
	got := fb.Filters()
	if len(got) != len(d.Filters) || fb.SearchTerm() != d.Query {
		return errors.New("the saved query cannot be applied to this list")
	}
	for i, f := range d.Filters {
		if got[i].Field != f.Field || got[i].Operator != f.Op || got[i].Value != f.Value {
			return errors.New("the saved query cannot be applied to this list")
		}
	}
	if d.Sort != "" {
		l.table.SortField, l.table.SortDesc = strings.TrimPrefix(d.Sort, "-"), strings.HasPrefix(d.Sort, "-")
	}
	return nil
}
