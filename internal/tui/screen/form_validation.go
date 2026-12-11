package screen

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Validation contract (docs/solutions aggregate-validation-errors): a pass
// collects every problem, never just the first. It runs for all fields on
// submit and for the field being left (plus its password pair) on exit; the
// result is f.problems, keyed by field index, and the first one takes focus.

// enumRe finds an upper-case option list in a schema description, e.g.
// "Provider type (OIDC, GOOGLE, OKTA, AZURE)". "e.g." lists do not match.
var enumRe = regexp.MustCompile(`\(([A-Z][A-Z0-9_]*(?:, [A-Z][A-Z0-9_]*)+)\)`)

// enumOptions returns the closed option list a description declares, or nil.
func enumOptions(desc string) []string {
	if m := enumRe.FindStringSubmatch(desc); m != nil {
		return strings.Split(m[1], ", ")
	}
	return nil
}

// fieldProblem is the message for one field's current value, or "".
// The password pair is checked by pairProblem, which needs both values.
func (f *FormScreen) fieldProblem(i int) string {
	ff := f.fields[i]
	if ff.def.Type == "bool" {
		return ""
	}
	val := strings.TrimSpace(ff.input.Value())
	if val == "" {
		if ff.def.Required {
			return "is required"
		}
		return ""
	}
	if ff.def.Type == "int" {
		if _, err := strconv.Atoi(val); err != nil {
			return "must be a whole number"
		}
	}
	if len(ff.enum) > 0 && !(f.mode == "edit" && val == ff.original) {
		for _, o := range ff.enum {
			if strings.EqualFold(o, val) {
				return ""
			}
		}
		return "must be one of " + strings.Join(ff.enum, ", ")
	}
	return ""
}

// pairProblem reports a password confirmation that differs from its password.
func (f *FormScreen) pairProblem() (int, string) {
	pw, confirm := -1, -1
	for i, ff := range f.fields {
		switch ff.def.Name {
		case "password":
			pw = i
		case "password_confirm":
			confirm = i
		}
	}
	if pw < 0 || confirm < 0 || !f.fields[pw].synthetic {
		return -1, ""
	}
	if f.fields[pw].input.Value() != f.fields[confirm].input.Value() {
		return confirm, "does not match Password"
	}
	return -1, ""
}

// validateAll recomputes every problem and focuses the first.
func (f *FormScreen) validateAll() int {
	f.problems = map[int]string{}
	for i := range f.fields {
		if msg := f.fieldProblem(i); msg != "" {
			f.problems[i] = msg
		}
	}
	if i, msg := f.pairProblem(); i >= 0 && f.problems[i] == "" {
		f.problems[i] = msg
	}
	if idx := f.problemIndexes(); len(idx) > 0 {
		f.focusField(idx[0])
	}
	return len(f.problems)
}

// revalidate refreshes one field (and the password pair) when focus leaves it.
func (f *FormScreen) revalidate(i int) {
	if i < 0 || i >= len(f.fields) {
		return
	}
	if f.problems == nil {
		f.problems = map[int]string{}
	}
	delete(f.problems, i)
	if msg := f.fieldProblem(i); msg != "" {
		f.problems[i] = msg
	}
	// A mismatch is raised when leaving the confirmation (or on submit), never
	// while the password is still being typed; changing the password may clear it.
	switch f.fields[i].def.Name {
	case "password_confirm":
		if k, msg := f.pairProblem(); k == i && f.problems[i] == "" {
			f.problems[i] = msg
		}
	case "password":
		if k, _ := f.pairProblem(); k < 0 {
			for j, ff := range f.fields {
				if ff.def.Name == "password_confirm" && f.fieldProblem(j) == "" {
					delete(f.problems, j)
				}
			}
		}
	}
}

func (f *FormScreen) problemIndexes() []int {
	idx := make([]int, 0, len(f.problems))
	for i := range f.problems {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	return idx
}

// problemSummary is the inline block: a count, then one line per problem
// (capped; the rest are counted, and each field also carries its own marker).
func (f *FormScreen) problemSummary(listAll bool) []string {
	idx := f.problemIndexes()
	if len(idx) == 0 {
		return nil
	}
	noun := "problems"
	if len(idx) == 1 {
		noun = "problem"
	}
	out := []string{fmt.Sprintf("%d %s to fix before saving", len(idx), noun)}
	if !listAll {
		return out
	}
	const maxListed = 5
	for n, i := range idx {
		if n == maxListed {
			out = append(out, fmt.Sprintf("  and %d more", len(idx)-maxListed))
			break
		}
		out = append(out, "  ! "+f.fields[i].label+" "+f.problems[i])
	}
	return out
}
