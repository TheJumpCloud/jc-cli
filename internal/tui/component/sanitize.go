package component

import "github.com/TheJumpCloud/jc-cli/internal/tui/safetext"

// SanitizeTerminalText makes untrusted text (names, payloads, renderer output)
// safe to print: single-line, no terminal-interpretable byte, no bidi or
// invisible format character. It is idempotent. See safetext.Text for the rules.
// Styling must be added after sanitizing, never before.
func SanitizeTerminalText(s string) string { return safetext.Text(s) }

func lineBreakGlyph() string { return safetext.LineBreakGlyph() }
