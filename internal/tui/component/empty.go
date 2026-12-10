package component

import (
	"regexp"
	"strings"

	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
)

// Empty, Loading and ErrorPanel share this renderer. None of them owns a
// timer, a clock read in View, or a hardcoded key: elapsed time comes from an
// injected clock, spinner frames from the caller's tick, and the available
// actions from bindings the caller has actually installed.

// line is one logical line of a state panel before wrapping.
type line struct {
	text string
	st   lipgloss.Style
	left bool // left-aligned (skeleton rows) instead of centered
	drop bool // decoration that may be dropped when height is tight
}

var (
	ansiRe    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	spaceRuns = regexp.MustCompile(`[\s\x00-\x1f\x7f]+`)
)

// clean strips escape sequences and collapses control characters/whitespace.
func clean(s string) string {
	return strings.TrimSpace(spaceRuns.ReplaceAllString(ansiRe.ReplaceAllString(s, ""), " "))
}

// actionLines lists enabled, keyed bindings. A binding without a key or
// description, or a disabled one, is never advertised.
func actionLines(w int, bs []key.Binding) []line {
	var chunks []string
	for _, b := range bs {
		h := b.Help()
		if !b.Enabled() || clean(h.Key) == "" || clean(h.Desc) == "" {
			continue
		}
		chunks = append(chunks, clean(h.Key)+" "+clean(h.Desc))
	}
	var out []line
	cur := ""
	for _, c := range chunks {
		c = cutWidth(c, w)
		switch {
		case cur == "":
			cur = c
		case lipgloss.Width(cur)+lipgloss.Width(" · ")+lipgloss.Width(c) <= w:
			cur += " · " + c
		default:
			out = append(out, line{text: cur, st: style.Help})
			cur = c
		}
	}
	if cur != "" {
		out = append(out, line{text: cur, st: style.Help})
	}
	return out
}

// cutWidth truncates s to at most w display cells, dropping runes that cannot fit.
func cutWidth(s string, w int) string {
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if used+rw > w {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	return b.String()
}

// wrap breaks s into lines no wider than w cells, hard-breaking long words.
func wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	var out []string
	cur := ""
	flush := func() {
		if cur != "" {
			out = append(out, cur)
			cur = ""
		}
	}
	for _, word := range strings.Fields(s) {
		for lipgloss.Width(word) > w {
			head := cutWidth(word, w)
			if head == "" { // a wide rune that can never fit
				word = strings.TrimPrefix(word, string([]rune(word)[:1]))
				continue
			}
			flush()
			out = append(out, head)
			word = word[len(head):]
		}
		switch {
		case word == "":
		case cur == "":
			cur = word
		case lipgloss.Width(cur)+1+lipgloss.Width(word) <= w:
			cur += " " + word
		default:
			flush()
			cur = word
		}
	}
	flush()
	return out
}

// render lays out body and footer lines inside exactly w x h cells (centered),
// or as bare unstyled lines of at most w x h cells when plain is set.
func render(w, h int, plain bool, plainText string, body, footer []line) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	if plain && strings.TrimSpace(plainText) != "" {
		body, footer = nil, nil
		for _, l := range strings.Split(plainText, "\n") {
			body = append(body, line{text: l})
		}
	}
	var all []line
	expand := func(ls []line) []line {
		var o []line
		for _, l := range ls {
			if l.left {
				l.text = cutWidth(l.text, w)
				o = append(o, l)
				continue
			}
			ws := wrap(clean(l.text), w)
			if len(ws) == 0 {
				o = append(o, line{drop: l.drop})
			}
			for _, t := range ws {
				nl := l
				nl.text = t
				o = append(o, nl)
			}
		}
		return o
	}
	body, footer = expand(body), expand(footer)
	all = fit(w, h, body, footer)

	var sb []string
	for _, l := range all {
		if plain {
			sb = append(sb, l.text)
			continue
		}
		t := l.st.Render(l.text)
		if l.left {
			sb = append(sb, lipgloss.PlaceHorizontal(w, lipgloss.Left, t))
		} else {
			sb = append(sb, lipgloss.PlaceHorizontal(w, lipgloss.Center, t))
		}
	}
	out := strings.Join(sb, "\n")
	if plain {
		return out
	}
	return lipgloss.PlaceVertical(h, lipgloss.Center, out)
}

// fit reduces body+footer to at most h lines: decoration first, then blank
// spacers, then trailing body lines (marked with an ellipsis).
func fit(w, h int, body, footer []line) []line {
	total := func() int { return len(body) + len(footer) }
	for total() > h && len(body) > 0 && body[len(body)-1].drop {
		body = body[:len(body)-1]
	}
	if total() > h {
		var nb []line
		for _, l := range body {
			if l.text != "" {
				nb = append(nb, l)
			}
		}
		body = nb
	}
	if total() > h {
		if len(footer) > h/2 {
			footer = footer[:h/2]
		}
		body = body[:h-len(footer)]
		last := &body[len(body)-1]
		last.text = cutWidth(last.text, w-1) + "…"
	}
	return append(body, footer...)
}

// Empty renders a centered, truthful "nothing here" state.
type Empty struct {
	Width, Height int
	// Noun is the plural resource name, e.g. "users".
	Noun string
	// Filter is the active filter text; when set the message says the filter
	// matched nothing rather than that nothing exists.
	Filter string
	// Actions are bindings the caller has installed and wants advertised
	// (clear filter, create, ...). A read_only caller simply omits create.
	Actions []key.Binding
	// Plain drops styling; PlainText, when set, replaces the generated text.
	Plain     bool
	PlainText string
}

// View renders the empty state.
func (e Empty) View() string {
	noun := clean(e.Noun)
	if noun == "" {
		noun = "results"
	}
	msg := "No " + noun + " found."
	if f := clean(e.Filter); f != "" {
		msg = "No " + noun + " match `" + f + "`."
	}
	body := []line{{text: msg, st: style.Subtitle}}
	var footer []line
	if !e.Plain {
		footer = append([]line{{}}, actionLines(e.Width, e.Actions)...)
		if len(footer) == 1 {
			footer = nil
		}
	}
	return render(e.Width, e.Height, e.Plain, e.PlainText, body, footer)
}
