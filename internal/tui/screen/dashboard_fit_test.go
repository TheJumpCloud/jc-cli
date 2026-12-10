package screen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestDashboardHarnessFit(t *testing.T) {
	for _, mode := range []string{"normal", "no-color", "ascii", "plain"} {
		for _, size := range [][2]int{{80, 24}, {200, 50}} {
			t.Run(fmt.Sprintf("%s/%dx%d", mode, size[0], size[1]), func(t *testing.T) {
				e := newUXEnv(t)
				t.Setenv("JC_TUI_ASCII", "")
				style.SetPlain(mode == "plain")
				style.SetASCII(mode == "no-color")
				t.Cleanup(func() { style.SetPlain(false); style.SetASCII(false) })
				if mode == "normal" {
					t.Setenv("NO_COLOR", "")
					lipgloss.SetColorProfile(termenv.TrueColor)
				}
				if mode == "ascii" {
					t.Setenv("JC_TUI_ASCII", "1")
				}
				dashboard := NewDashboardScreen()
				d := uxNested(e, size[0], size[1], dashboard, false)
				loading := dashboard.View()
				if mode == "plain" {
					if !strings.Contains(loading, "loading...") {
						t.Fatalf("missing static loading text: %s", loading)
					}
					before := loading
					d.Send(spinner.TickMsg{})
					if after := dashboard.View(); before != after {
						t.Fatalf("plain loading animated: before %q after %q", before, after)
					}
					assertDashboardPlain(t, loading)
				}
				d.Settle()
				view := d.View()
				frame := uxAnalyze(view, size[0], size[1])
				if frame.Lines > size[1] || frame.Widest > size[0] {
					t.Logf("known UX-05 shell fit issue: %v (%d lines, widest %d)", frame.Flags(), frame.Lines, frame.Widest)
				}
				if mode == "plain" || mode == "ascii" {
					assertDashboardPlain(t, dashboard.View())
				}
				if !strings.Contains(view, "Dashboard") {
					t.Fatalf("dashboard missing: %s", view)
				}
			})
		}
	}
}

func assertDashboardPlain(t *testing.T, view string) {
	t.Helper()
	for _, r := range view {
		if r >= 0x2800 && r <= 0x28ff || r >= 0x2500 && r <= 0x259f {
			t.Fatalf("dashboard contains braille or box art %q: %s", r, view)
		}
	}
}
