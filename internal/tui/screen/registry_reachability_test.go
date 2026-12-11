package screen

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// Every leaf on the home screen must be reachable: it lists through an
// endpoint or its own ListFunc, or it opens a bespoke screen. An entry with
// none of the three opens the generic list with nothing to fetch and shows
// "No results" on an org that has data — which is how eight areas (agents,
// access certification, Password Vault, ...) shipped broken while the schema
// parity test passed.
func TestEveryHomeEntryHasAReadPath(t *testing.T) {
	entries := tui.BuildRegistry()
	r := NewDestinationResolver(entries)
	for _, e := range tui.FlattenEntries(entries) {
		if len(e.SubMenu) > 0 || e.ListEndpoint != "" || e.ListFunc != nil {
			continue
		}
		s, err := r.Screen(EntryDestination(e))
		if err != nil {
			t.Errorf("%s (%s): %v", e.Key, e.DisplayName, err)
			continue
		}
		if _, generic := s.(*ListScreen); generic {
			t.Errorf("%s (%s): no list endpoint or ListFunc, yet it opens the generic list, "+
				"which will show \"No results\"", e.Key, e.DisplayName)
		}
	}
}

// Every registry entry, children included, resolves through the one resolver
// to a screen of the right kind.
func TestT46EveryRegistryEntryResolves(t *testing.T) {
	entries := tui.BuildRegistry()
	r := NewDestinationResolver(entries)
	n := 0
	for _, e := range tui.FlattenEntries(entries) {
		n++
		s, err := r.Screen(EntryDestination(e))
		if err != nil || s == nil {
			t.Errorf("%s: %v", e.Key, err)
			continue
		}
		_, isSub := s.(*SubMenuScreen)
		if isSub != (len(e.SubMenu) > 0) {
			t.Errorf("%s: sub-menu=%v but opens %T", e.Key, len(e.SubMenu) > 0, s)
		}
	}
	if n < 70 {
		t.Fatalf("walked only %d entries; the walk has gone blind", n)
	}
}

// bespokeScreens is a table of screens, not a registry: every key in it must be
// a registry entry that has no list of its own.
func TestT46BespokeTableHasNoOrphans(t *testing.T) {
	entries := tui.BuildRegistry()
	for key := range bespokeScreens {
		e, ok := tui.FindEntry(entries, key)
		if !ok {
			t.Errorf("bespokeScreens has %q, which is not in the registry", key)
			continue
		}
		if e.ListFunc != nil || len(e.SubMenu) > 0 {
			t.Errorf("%s is bespoke and also lists or groups", key)
		}
	}
}

// The specialised routes land on their own screens, and Directory
// Integrations (the inventory) is not Cloud Directories (the sub-menu).
func TestT46SpecialisedRoutes(t *testing.T) {
	entries := tui.BuildRegistry()
	r := NewDestinationResolver(entries)
	for key, want := range map[string]any{
		"directories": &DirectoriesListScreen{}, "cloud-directories": &SubMenuScreen{},
		"system-insights": &TablePickerScreen{}, "insights": &InsightsFormScreen{},
		"recipes": &RecipeListScreen{}, "bundles": &BundlesListScreen{},
		"apple-mdm-payloads": &AppleMDMPayloadsListScreen{}, "windows-mdm-csp": &WindowsMDMCSPListScreen{},
		"password-policies": &PasswordPolicyScreen{}, "mfa-overview": &MFAOverviewScreen{},
		"device-settings": &DeviceSettingsScreen{}, "patch-management": &PatchPoliciesListScreen{},
		"device-assets": &ListScreen{}, "reports-saved": &ListScreen{}, "users": &ListScreen{},
	} {
		s, err := r.Screen(Destination{Destination: session.Destination{Resource: key}})
		if err != nil {
			t.Errorf("%s: %v", key, err)
			continue
		}
		if reflect.TypeOf(s) != reflect.TypeOf(want) {
			t.Errorf("%s opens %T, want %T", key, s, want)
		}
	}
}

// Walking the grid with the keyboard reaches every registry entry, and Enter
// on each pushes a screen (never an error flash).
func TestT46HomeGridReachesEveryEntry(t *testing.T) {
	overrideBookmarks(t, nil)
	entries := tui.BuildRegistry()
	for _, size := range [][2]int{{80, 24}, {200, 50}, {70, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := NewHomeScreen(entries)
			h.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			seen := map[string]bool{}
			cols := h.buildColumns()
			for c := range cols {
				h.gridCur = gridCursor{col: c}
				for r := range h.selectable(cols[c]) {
					h.gridCur.row = r
					e := h.currentGridEntry()
					if e == nil {
						t.Fatalf("col %d row %d: no entry", c, r)
					}
					seen[e.Key] = true
					_, cmd := h.Update(tea.KeyMsg{Type: tea.KeyEnter})
					if cmd == nil {
						t.Errorf("%s: enter does nothing", e.Key)
						continue
					}
					if _, ok := cmd().(tui.PushScreenMsg); !ok {
						t.Errorf("%s: enter does not push a screen (%T)", e.Key, cmd())
					}
				}
			}
			for _, e := range entries {
				if !seen[e.Key] {
					t.Errorf("%s (%s) is not reachable on the grid at %dx%d", e.Key, e.DisplayName, size[0], size[1])
				}
			}
		})
	}
}

// A sub-menu's children open through the same resolver.
func TestT46SubMenuChildrenOpen(t *testing.T) {
	for _, parent := range tui.BuildRegistry() {
		if len(parent.SubMenu) == 0 {
			continue
		}
		s := NewSubMenuScreen(parent.DisplayName, parent.SubMenu)
		for i, child := range parent.SubMenu {
			s.cursor = i
			_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
			push, ok := cmd().(tui.PushScreenMsg)
			if !ok {
				t.Errorf("%s/%s: enter does not push", parent.Key, child.Key)
				continue
			}
			if push.Screen.Title() != child.DisplayName {
				t.Errorf("%s/%s opens %q", parent.Key, child.Key, push.Screen.Title())
			}
		}
	}
}

// No home entry may show a raw schema key as its name.
func TestHomeEntriesHaveDisplayNames(t *testing.T) {
	for _, e := range tui.BuildRegistry() {
		if e.DisplayName == e.Key && e.DisplayName != "" && e.DisplayName[0] >= 'a' && e.DisplayName[0] <= 'z' {
			t.Errorf("%s has no display name", e.Key)
		}
	}
}
