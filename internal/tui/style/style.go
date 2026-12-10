// Package style provides lipgloss styles and colors for the TUI.
// This is a leaf package imported by both tui/ and its sub-packages
// to avoid circular imports.
package style

import "github.com/charmbracelet/lipgloss"

// Colors used throughout the TUI.
var (
	ColorPrimary   = lipgloss.AdaptiveColor{Light: "#5B21B6", Dark: "#A78BFA"}
	ColorSecondary = lipgloss.AdaptiveColor{Light: "#0E7490", Dark: "#22D3EE"}
	ColorSuccess   = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	ColorWarning   = lipgloss.AdaptiveColor{Light: "#92400E", Dark: "#FBBF24"}
	ColorError     = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	ColorMuted     = lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#9CA3AF"}
	ColorBorder    = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#6B7280"}
	ColorHighlight = lipgloss.AdaptiveColor{Light: "#6D28D9", Dark: "#C4B5FD"}
	ColorText      = lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F9FAFB"}
	ColorDimText   = ColorMuted
	colorSelection = lipgloss.AdaptiveColor{Light: "#DDD6FE", Dark: "#4C1D95"}
)

// Semantic styles; selection callers must render a visible gutter.
var (
	H1         = lipgloss.NewStyle().Bold(true).Foreground(ColorPrimary)
	H2         = lipgloss.NewStyle().Bold(true).Foreground(ColorPrimary).BorderBottom(true).BorderStyle(lipgloss.NormalBorder()).BorderForeground(ColorBorder)
	Label      = lipgloss.NewStyle().Foreground(ColorDimText)
	Value      = lipgloss.NewStyle().Foreground(ColorText)
	Hint       = lipgloss.NewStyle().Foreground(ColorMuted)
	BadgeOK    = lipgloss.NewStyle().Foreground(ColorSuccess)
	BadgeWarn  = lipgloss.NewStyle().Foreground(ColorWarning)
	BadgeErr   = lipgloss.NewStyle().Foreground(ColorError)
	BadgeInfo  = lipgloss.NewStyle().Foreground(ColorSecondary)
	BadgeMuted = Hint
	Selected   = lipgloss.NewStyle().Bold(true).Foreground(ColorText).Background(colorSelection)
	Focus      = lipgloss.NewStyle().Bold(true).Foreground(ColorHighlight)
	Border     = lipgloss.NewStyle().BorderStyle(lipgloss.NormalBorder()).BorderForeground(ColorBorder)

	Title = H1

	Subtitle = lipgloss.NewStyle().
			Foreground(ColorSecondary).
			Bold(true)

	TableHeader = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorSecondary).
			BorderBottom(true).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder)

	SelectedRow = Selected

	NormalRow = lipgloss.NewStyle().
			Foreground(ColorText)

	DimRow = lipgloss.NewStyle().
		Foreground(ColorDimText)

	FilterInput = lipgloss.NewStyle().
			Foreground(ColorText).
			BorderStyle(lipgloss.RoundedBorder()).
			BorderForeground(ColorPrimary).
			Padding(0, 1)

	FilterChip = lipgloss.NewStyle().
			Foreground(ColorText).
			Background(colorSelection).
			Padding(0, 1).
			MarginRight(1)

	Breadcrumb = lipgloss.NewStyle().
			Foreground(ColorDimText)

	BreadcrumbActive = lipgloss.NewStyle().
				Foreground(ColorHighlight).
				Bold(true)

	StatusBar = lipgloss.NewStyle().
			Foreground(ColorDimText).
			BorderTop(true).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder)

	Help = Hint

	Error = lipgloss.NewStyle().
		Foreground(ColorError).
		Bold(true)

	Success = lipgloss.NewStyle().
		Foreground(ColorSuccess)

	Category = lipgloss.NewStyle().
			Foreground(ColorSecondary).
			Bold(true).
			MarginTop(1)

	ResourceName = lipgloss.NewStyle().
			Foreground(ColorText)

	ResourceVerbs = lipgloss.NewStyle().
			Foreground(ColorMuted)

	FieldKey = lipgloss.NewStyle().
			Foreground(ColorSecondary).
			Bold(true)

	FieldValue = lipgloss.NewStyle().
			Foreground(ColorText)

	SortIndicator = lipgloss.NewStyle().
			Foreground(ColorWarning)

	Spinner = lipgloss.NewStyle().
		Foreground(ColorPrimary)

	SectionHeader = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorPrimary).
			BorderBottom(true).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder).
			MarginTop(1)

	WidgetBox = lipgloss.NewStyle().
			BorderStyle(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(1, 2)

	SectionDivider = lipgloss.NewStyle().
			Foreground(ColorBorder)
)
