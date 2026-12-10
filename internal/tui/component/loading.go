package component

import (
	"fmt"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const skeletonRows = 5

// Loading renders a centered loading state with elapsed time and skeleton
// rows. It never ticks: the caller advances Frame and re-renders.
type Loading struct {
	Width, Height int
	// Noun is the plural resource name, e.g. "users".
	Noun string
	// Started and Now give the elapsed time. Now is the caller's clock;
	// View never reads the wall clock itself. Either unset hides the timer.
	Started time.Time
	Now     func() time.Time
	// Frame selects the spinner glyph (caller-driven).
	Frame int
	// SkeletonWidths are the table column widths for the dim placeholder rows.
	SkeletonWidths []int
	// Actions are installed bindings to advertise (e.g. cancel).
	Actions []key.Binding
	// Plain shows PlainText only: no spinner, skeleton or animation.
	Plain     bool
	PlainText string
}

// View renders the loading state.
func (l Loading) View() string {
	noun := clean(l.Noun)
	if noun == "" {
		noun = "data"
	}
	text := "Loading " + noun + "…"
	if l.Plain {
		if strings.TrimSpace(l.PlainText) == "" {
			l.PlainText = text
		}
		return render(l.Width, l.Height, true, l.PlainText, nil, nil)
	}
	if l.Now != nil && !l.Started.IsZero() {
		text += " " + formatElapsed(l.Now().Sub(l.Started))
	}
	f := l.Frame % len(spinnerFrames)
	if f < 0 {
		f += len(spinnerFrames)
	}
	body := []line{{text: spinnerFrames[f] + " " + text, st: style.Spinner}}
	footer := actionLines(l.Width, l.Actions)
	if len(footer) > 0 {
		body = append(body, line{})
	}
	if len(l.SkeletonWidths) > 0 {
		body = append(body, line{drop: true})
		for i := 0; i < skeletonRows; i++ {
			body = append(body, line{text: skeletonRow(l.SkeletonWidths, l.Width), st: style.DimRow, left: true, drop: true})
		}
	}
	return render(l.Width, l.Height, false, "", body, footer)
}

// skeletonRow draws one placeholder row of column-wide blocks, clipped to w.
func skeletonRow(widths []int, w int) string {
	var sb strings.Builder
	used := 0
	for i, cw := range widths {
		if cw <= 0 {
			continue
		}
		if i > 0 && used > 0 {
			if used+2 >= w {
				break
			}
			sb.WriteString("  ")
			used += 2
		}
		if cw > w-used {
			cw = w - used
		}
		sb.WriteString(strings.Repeat("░", cw))
		used += cw
	}
	return sb.String()
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
