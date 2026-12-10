package style

import (
	"os"
	"sync/atomic"

	"github.com/charmbracelet/bubbles/spinner"
)

// Glyph inventory (Unicode / ASCII):
// tabs and focus ▸ › / >; arrows ← → ↑ ↓ / <- -> ^ v;
// chart █ ░ and spark ▁▂▃▄▅▆▇█ / # . and .:-=+*#@;
// spinner braille / -\|/; ellipsis … / ...; selected ▌ / >;
// borders ─│╭╮╰╯═║ / none; bullets • ◉ ✓ ✗ / * o + x.
// Screen migrations must use these equivalents rather than literal glyphs.
type GlyphSet struct {
	Focus, Selected, Filled, Empty, Metric, LeftRight string
	Spark                                             string
	Spinner                                           spinner.Spinner
}

var plain atomic.Bool
var ascii atomic.Bool

// SetASCII selects ASCII glyphs at startup.
func SetASCII(v bool) { ascii.Store(v) }

// SetPlain configures plain rendering at startup, before screens are created.
func SetPlain(v bool) { plain.Store(v) }
func Plain() bool     { return plain.Load() }

// Glyphs returns the set for this terminal. Plain mode always uses ASCII.
func Glyphs() GlyphSet {
	if Plain() || ascii.Load() || os.Getenv("TERM") == "linux" || os.Getenv("JC_TUI_ASCII") == "1" {
		return GlyphSet{">", ">", "#", ".", "o", "left/right", ".:-=+*#@", spinner.Line}
	}
	return GlyphSet{"▸", "▌", "█", "░", "◉", "←→", "▁▂▃▄▅▆▇█", spinner.Dot}
}
