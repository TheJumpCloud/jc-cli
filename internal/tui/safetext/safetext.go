// Package safetext holds the terminal-text sanitizer. It is a leaf package so
// both the session (typed confirmation phrases) and the components (what is
// shown) strip exactly the same text.
package safetext

import (
	"strings"
	"unicode/utf8"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
)

// LineBreakGlyph is what \n and \r turn into, so a break in data stays
// visible instead of vanishing. The style package has no token for it yet, so
// this reuses U+00B7 (already inventoried) with an ASCII fallback keyed on the
// same test statcard uses.
func LineBreakGlyph() string {
	if style.Glyphs().Filled == "#" {
		return "|"
	}
	return "\u00b7"
}

// Text makes untrusted text (names, payloads, renderer
// output) safe to print. The result is single-line and contains no byte the
// terminal could interpret:
//   - ESC sequences (CSI, OSC, DCS, APC, PM, SOS and two-byte escapes, with BEL
//     or ST terminators) are removed whole, as are their 8-bit C1 forms
//     (U+0090..U+009F); an unterminated string sequence swallows the rest.
//   - C0 controls and DEL are dropped; tab becomes four spaces; \n, \r (and
//     CRLF as one), U+2028 and U+2029 become one visible line-break glyph
//     (U+00B7, or "|" in ASCII/plain mode).
//   - bidi and invisible format controls (U+202A-202E, U+2066-2069, U+200E/F,
//     U+061C, ZWSP U+200B, U+2060-2064, U+180E, BOM U+FEFF) are dropped. ZWJ,
//     ZWNJ and variation selectors stay so emoji and scripts still render.
//   - invalid UTF-8 becomes U+FFFD.
//
// It is idempotent. Styling must be added after sanitizing, never before.
func Text(s string) string {
	if !needsSanitizing(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			i++
			switch {
			case c == 0x1b:
				i = skipEscape(s, i)
			case c == '\t':
				b.WriteString("    ")
			case c == '\n', c == '\r':
				if c == '\r' && i < len(s) && s[i] == '\n' {
					i++
				}
				b.WriteString(LineBreakGlyph())
			case c >= 0x20 && c != 0x7f:
				b.WriteByte(c)
			}
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == utf8.RuneError && n == 1:
			b.WriteRune(utf8.RuneError)
		case r >= 0x90 && r <= 0x9f:
			i = skipC1(s, i, r)
		case r < 0xa0, isFormatControl(r):
		case r == 0x2028 || r == 0x2029:
			b.WriteString(LineBreakGlyph())
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func needsSanitizing(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			return true
		}
	}
	return false
}

func isFormatControl(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 ||
		r == 0x200e || r == 0x200f || r == 0x061c ||
		r == 0x200b || r >= 0x2060 && r <= 0x2064 || r == 0x180e || r == 0xfeff
}

// skipC1 consumes the body of a C1 control at s[i-width:i].
func skipC1(s string, i int, r rune) int {
	switch r {
	case 0x9b:
		return skipCSI(s, i)
	case 0x90, 0x98, 0x9d, 0x9e, 0x9f:
		return skipString(s, i)
	}
	return i
}

// skipEscape consumes what follows an ESC at s[i-1].
func skipEscape(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch c := s[i]; {
	case c == '[':
		return skipCSI(s, i+1)
	case c == ']' || c == 'P' || c == '_' || c == '^' || c == 'X':
		return skipString(s, i+1)
	case c >= 0x20 && c <= 0x2f: // nF: intermediates, then a final byte
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
			i++
		}
		if i < len(s) && s[i] >= 0x30 && s[i] <= 0x7e {
			i++
		}
		return i
	case c >= 0x30 && c <= 0x7e:
		return i + 1
	}
	return i // a lone ESC; what follows is handled on its own
}

// skipCSI consumes parameters, intermediates and the final byte. A byte outside
// that grammar aborts the sequence and is left for the caller.
func skipCSI(s string, i int) int {
	for i < len(s) && s[i] >= 0x20 && s[i] <= 0x3f {
		i++
	}
	if i < len(s) && s[i] >= 0x40 && s[i] <= 0x7e {
		i++
	}
	return i
}

// skipString consumes up to and including BEL, ESC \ or U+009C; it swallows
// the rest of the input when unterminated, as a terminal would. A bare ESC
// ends it without being consumed.
func skipString(s string, i int) int {
	for i < len(s) {
		switch {
		case s[i] == 0x07:
			return i + 1
		case s[i] == 0x1b: // ST, or an abort: terminals restart parsing at ESC
			if i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
			return i
		case s[i] == 0xc2 && i+1 < len(s) && s[i+1] == 0x9c:
			return i + 2
		}
		i++
	}
	return i
}
