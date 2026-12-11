package screen

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var labelAcronyms = map[string]string{
	"url": "URL", "id": "ID", "ip": "IP", "sso": "SSO", "mfa": "MFA", "os": "OS", "totp": "TOTP",
	"ssh": "SSH", "api": "API", "dns": "DNS", "ldap": "LDAP", "uri": "URI", "oidc": "OIDC", "saml": "SAML",
}

var labelOverrides = map[string]string{
	"firstname": "First name", "lastname": "Last name", "displayname": "Display name",
	"password_confirm": "Confirm password",
}

// humanLabel turns a wire name ("jobTitle", "cost_center") into "Job title".
func humanLabel(name string) string {
	if l, ok := labelOverrides[name]; ok {
		return l
	}
	var words []string
	cur := []rune{}
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	rs := []rune(name)
	for i, r := range rs {
		switch {
		case r == '_' || r == '-' || r == ' ':
			flush()
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(rs[i-1]):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	for i, w := range words {
		if a, ok := labelAcronyms[w]; ok {
			words[i] = a
		}
	}
	if len(words) == 0 {
		return name
	}
	if _, ok := labelAcronyms[strings.ToLower(words[0])]; !ok {
		words[0] = strings.ToUpper(words[0][:1]) + words[0][1:]
	}
	return strings.Join(words, " ")
}

// formNoun is the singular lower-case object name: "Users" -> "user",
// "IP Lists" -> "IP list". Words written in capitals stay as acronyms.
func formNoun(e tui.ResourceEntry) string {
	words := strings.Fields(e.DisplayName)
	if len(words) == 0 {
		return e.Key
	}
	last := len(words) - 1
	w := words[last]
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 3:
		w = w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "sses"):
		w = w[:len(w)-2]
	case strings.HasSuffix(w, "ss"), strings.HasSuffix(w, "us"), strings.HasSuffix(w, "ware"):
	case strings.HasSuffix(w, "s") && len(w) > 1:
		w = w[:len(w)-1]
	}
	words[last] = w
	for i, x := range words {
		if x != strings.ToUpper(x) || len(x) == 1 {
			words[i] = strings.ToLower(x)
		}
	}
	return safe(strings.Join(words, " "))
}

// secretField reports a field the form must mask and keep out of every preview.
// The schema has no secret flag yet, so this reads its description markers.
func secretField(fd schema.FieldDef) bool {
	d := strings.ToLower(fd.Description)
	return strings.Contains(d, "write-only") || strings.Contains(d, "secret") || strings.Contains(d, "password")
}

// skippedComplex lists the editable-looking fields the form cannot edit
// (arrays and objects), so the form can say so instead of dropping them silently.
func skippedComplex(e tui.ResourceEntry) []string {
	var out []string
	for _, fd := range e.Schema.Fields {
		if !fd.ReadOnly && fd.Name != e.Schema.IDField && (fd.Type == "array" || fd.Type == "object" || strings.HasSuffix(fd.Type, "[]")) {
			out = append(out, fd.Name)
		}
	}
	return out
}

func (f *FormScreen) verb() string {
	if f.mode == "edit" {
		return "update"
	}
	return "create"
}

// complexNote is the count and CLI path for fields this form cannot edit.
func (f *FormScreen) complexNote() string {
	if len(f.complex) == 0 {
		return ""
	}
	noun := "fields"
	if len(f.complex) == 1 {
		noun = "field"
	}
	note := fmt.Sprintf("%d %s not editable here", len(f.complex), noun)
	if p := f.entry.WritePath(f.verb()); len(p) > 0 {
		note += " (use " + strings.Join(p, " ") + ")"
	}
	note += ": " + safe(strings.Join(f.complex, ", "))
	return note
}

func (f *FormScreen) cell(s string) string {
	w := f.width
	if w <= 0 {
		w = 80
	}
	return ansi.Truncate(s, w, "")
}

// fieldLines renders every field, with group headings when both a required and
// an optional group exist. focusLine is the line holding the focused field.
func (f *FormScreen) fieldLines() (lines []string, focusLine int) {
	labelW := 0
	for _, ff := range f.fields {
		labelW = max(labelW, lipgloss.Width(ff.label+ff.mark()))
	}
	labelW = min(labelW, 32)
	headings := false
	for _, ff := range f.fields {
		if ff.def.Required != f.fields[0].def.Required {
			headings = true
		}
	}
	for i, ff := range f.fields {
		if headings && (i == 0 || ff.def.Required != f.fields[i-1].def.Required) {
			title := "Optional"
			if ff.def.Required {
				title = "Required"
			}
			lines = append(lines, f.cell(style.Hint.Bold(true).Render(title)))
		}
		focused := i == f.focusIdx
		if focused {
			focusLine = len(lines)
		}
		prefix := "  "
		if focused {
			prefix = style.Glyphs().Focus + " "
		}
		label := ff.label + ff.mark()
		label += strings.Repeat(" ", max(0, labelW-lipgloss.Width(label)))
		var value string
		switch {
		case ff.def.Type == "bool":
			box, st := "[ ] no", style.FieldValue
			if ff.boolVal {
				box = "[x] yes"
			}
			if focused {
				st = style.FilterChip
			}
			value = st.Render(box)
		default:
			value = ff.input.View()
		}
		line := prefix + style.FieldKey.Render(label) + "  " + value
		if msg := f.problems[i]; msg != "" {
			line += "  " + style.Error.Render("! "+msg)
		}
		lines = append(lines, f.cell(line))
	}
	return lines, focusLine
}

func (ff formField) mark() string {
	if ff.def.Required {
		return " *"
	}
	return ""
}

// inputWidth sizes text inputs so label, value and an inline error share a line.
func (f *FormScreen) inputWidth() int {
	w := f.width
	if w <= 0 {
		w = 80
	}
	labelW := 0
	for _, ff := range f.fields {
		labelW = max(labelW, lipgloss.Width(ff.label+ff.mark()))
	}
	return max(12, min(32, w-2-min(labelW, 32)-2-20))
}

// updateFieldWidths recalculates textinput widths from the terminal width.
func (f *FormScreen) updateFieldWidths() {
	w := f.inputWidth()
	for i := range f.fields {
		f.fields[i].input.Width = w - 1
	}
}
