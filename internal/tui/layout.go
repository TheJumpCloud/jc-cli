package tui

import "github.com/charmbracelet/lipgloss"

// Bounds is an available rectangular area measured in terminal cells.
type Bounds struct{ Width, Height int }

// BodyBounds returns the terminal area left after the rendered shell chrome.
// A zero terminal dimension denotes an unknown dimension, not a tiny terminal.
func BodyBounds(width, height int, header, footer string) Bounds {
	b := Bounds{Width: width, Height: height}
	if height > 0 {
		b.Height = max(0, height-renderedHeight(header)-renderedHeight(footer))
	}
	return b
}

func renderedHeight(s string) int {
	if s == "" {
		return 0
	}
	return lipgloss.Height(s)
}

// ModalBounds returns the area within a rendered modal's frame.
func ModalBounds(width, height int, frame lipgloss.Style) Bounds {
	w, h := frame.GetFrameSize()
	return Bounds{Width: max(0, width-w), Height: max(0, height-h)}
}
