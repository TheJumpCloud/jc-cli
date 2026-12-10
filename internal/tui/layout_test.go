package tui

import (
	"github.com/charmbracelet/lipgloss"
	"testing"
)

func TestChromeBodyBounds(t *testing.T) {
	footer := lipgloss.NewStyle().BorderTop(true).BorderStyle(lipgloss.NormalBorder()).Width(80).Render("help")
	b := BodyBounds(80, 24, "header", footer)
	if b.Width != 80 || b.Height != 24-lipgloss.Height("header")-lipgloss.Height(footer) {
		t.Fatalf("bounds = %+v", b)
	}
	if b := BodyBounds(80, 0, "header", footer); b.Height != 0 {
		t.Fatalf("unknown height = %+v", b)
	}
	if b := BodyBounds(80, 1, "header", footer); b.Height != 0 {
		t.Fatalf("tiny height = %+v", b)
	}
}

func TestModalBounds(t *testing.T) {
	frame := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2)
	b := ModalBounds(80, 24, frame)
	if b.Width != 74 || b.Height != 20 {
		t.Fatalf("bounds = %+v", b)
	}
}
