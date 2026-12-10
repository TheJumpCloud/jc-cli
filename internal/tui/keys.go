package tui

import "github.com/charmbracelet/bubbles/key"

// Legacy maps remain unchanged until their screen callers migrate to bindings.
// GlobalKeys are available on all screens.
type GlobalKeys struct {
	Quit key.Binding
	Back key.Binding
	Help key.Binding
}

var GlobalKeyMap = GlobalKeys{
	Quit: key.NewBinding(
		key.WithKeys("q", "ctrl+c"),
		key.WithHelp("q", "quit"),
	),
	Back: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	),
	Help: key.NewBinding(
		key.WithKeys("?"),
		key.WithHelp("?", "help"),
	),
}

// NavigationKeys are used on screens with selectable lists.
type NavigationKeys struct {
	Up     key.Binding
	Down   key.Binding
	Enter  key.Binding
	Top    key.Binding
	Bottom key.Binding
}

var NavKeyMap = NavigationKeys{
	Up: key.NewBinding(
		key.WithKeys("up", "k"),
		key.WithHelp("k/up", "up"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "j"),
		key.WithHelp("j/down", "down"),
	),
	Enter: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "open"),
	),
	Top: key.NewBinding(
		key.WithKeys("g", "home"),
		key.WithHelp("g", "top"),
	),
	Bottom: key.NewBinding(
		key.WithKeys("G", "end"),
		key.WithHelp("G", "bottom"),
	),
}

// ListKeys are for the list screen.
type ListKeys struct {
	Filter    key.Binding
	Sort      key.Binding
	SortDir   key.Binding
	Refresh   key.Binding
	AllFields key.Binding
	Copy      key.Binding
	Export    key.Binding
}

var ListKeyMap = ListKeys{
	Filter: key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "filter"),
	),
	Sort: key.NewBinding(
		key.WithKeys("s"),
		key.WithHelp("s", "sort"),
	),
	SortDir: key.NewBinding(
		key.WithKeys("S"),
		key.WithHelp("S", "sort dir"),
	),
	Refresh: key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	),
	AllFields: key.NewBinding(
		key.WithKeys("a"),
		key.WithHelp("a", "all fields"),
	),
	Copy: key.NewBinding(
		key.WithKeys("c"),
		key.WithHelp("c", "copy id"),
	),
	Export: key.NewBinding(
		key.WithKeys("e"),
		key.WithHelp("e", "export"),
	),
}

// DetailKeys are for the detail screen.
type DetailKeys struct {
	Tab       key.Binding
	AllFields key.Binding
	Refresh   key.Binding
	Copy      key.Binding
	Export    key.Binding
}

// ContractKeyMap is the key contract for migrated screens. Legacy maps above
// and below remain available for screens that have not yet migrated.
var ContractKeyMap = struct {
	Back, Home, Help, Dashboard, Delete, RemoveLink, Edit, Export, CopyID, CopyEvent, CopyCLI, Settings, Left, Right, EventExplain key.Binding
}{
	Back:         key.NewBinding(key.WithKeys("ctrl+o"), key.WithHelp("ctrl+o", "back")),
	Home:         key.NewBinding(key.WithKeys("H"), key.WithHelp("H", "home")),
	Help:         key.NewBinding(key.WithKeys("f1", "?"), key.WithHelp("f1", "help")),
	Dashboard:    key.NewBinding(key.WithKeys("f2"), key.WithHelp("f2", "dashboard")),
	Delete:       key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "delete")),
	RemoveLink:   key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "remove link")),
	Edit:         key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
	Export:       key.NewBinding(key.WithKeys("ctrl+e"), key.WithHelp("ctrl+e", "export")),
	CopyID:       key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy id")),
	CopyEvent:    key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy JSON")),
	CopyCLI:      key.NewBinding(key.WithKeys("Y"), key.WithHelp("Y", "copy CLI")),
	Settings:     key.NewBinding(key.WithKeys(","), key.WithHelp(",", "settings")),
	Left:         key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("h/left", "left")),
	Right:        key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("l/right", "right")),
	EventExplain: key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "explain")),
}

// KeyAlias describes a temporary context-specific migration key. TeachOnly
// aliases must never invoke an action.
type KeyAlias struct {
	From, To, Context, Message string
	TeachOnly                  bool
}

var KeyMigrationAliases = []KeyAlias{
	{"c", "y", "copy ID", "Copy ID moved to y", false},
	{"E", "e", "edit", "Edit moved to e", false},
	{"d", "f2", "home", "Dashboard moved to F2", false},
	{"c", ",", "dashboard", "Settings moved to ,", false},
	{"d", "D", "delete", "Delete moved to D", true},
}

var DetailKeyMap = DetailKeys{
	Tab: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "associations"),
	),
	AllFields: key.NewBinding(
		key.WithKeys("a"),
		key.WithHelp("a", "all fields"),
	),
	Refresh: key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	),
	Copy: key.NewBinding(
		key.WithKeys("c"),
		key.WithHelp("c", "copy id"),
	),
	Export: key.NewBinding(
		key.WithKeys("e"),
		key.WithHelp("e", "export"),
	),
}
