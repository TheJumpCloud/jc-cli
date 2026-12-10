package component

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
)

func TestASCIICharts(t *testing.T) {
	t.Setenv("JC_TUI_ASCII", "1")
	views := []string{(BarChart{Title: "Bars", Focused: true, Items: []BarItem{{Label: "a", Value: 1}}}).View(), (Sparkline{Data: []int{0, 1}}).View(), (ProgressRing{Current: 1, Total: 2}).View(), (StatCard{Label: "Users", Value: "1", Selected: true}).View()}
	for _, view := range views {
		for _, r := range view {
			if r > 127 {
				t.Fatalf("non-ASCII %q in %q", r, view)
			}
		}
	}
	if !strings.Contains(views[3], style.Glyphs().Selected) {
		t.Fatal(views[3])
	}
}
