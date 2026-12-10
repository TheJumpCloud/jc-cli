package screen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"text/template/parse"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/recipe"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// A recipe step may use a value captured from an earlier step. The plan the
// user confirms cannot contain that value, so each step is rendered once at
// confirm time with a sentinel standing where the capture goes. At run time a
// command must equal that step's tokens everywhere except inside those slots.
var capSentinelRe = regexp.MustCompile("\x00([^\x00]*)\x00")

// recipeStepSpec is the confirmed shape of one step.
type recipeStepSpec struct {
	name string
	run  bool     // the plan shows the step will run
	toks []string // arguments; a captured slot holds a sentinel
	path string   // canonical command path resolved at confirm time (sessions only)
}

// scanTemplate counts field references to captured names and how many of them
// are a bare "{{ .name }}" substitution. unsafe is set when the template can
// reach the data map in a way the scan cannot follow ($, ., chains, templates).
func scanTemplate(src string, captured map[string]bool) (refs, slots int, unsafe bool, err error) {
	if !strings.Contains(src, "{{") {
		return 0, 0, false, nil
	}
	t, err := template.New("").Parse(src)
	if err != nil {
		return 0, 0, false, fmt.Errorf("template parse error: %w", err)
	}
	var walk func(n parse.Node)
	walkPipe := func(p *parse.PipeNode) {
		if p == nil {
			return
		}
		for _, d := range p.Decl {
			walk(d)
		}
		for _, c := range p.Cmds {
			walk(c)
		}
	}
	walkList := func(l *parse.ListNode) {
		if l == nil {
			return
		}
		for _, c := range l.Nodes {
			walk(c)
		}
	}
	walk = func(n parse.Node) {
		switch n := n.(type) {
		case *parse.ListNode:
			walkList(n)
		case *parse.ActionNode:
			p := n.Pipe
			if len(p.Decl) == 0 && len(p.Cmds) == 1 && len(p.Cmds[0].Args) == 1 {
				if f, ok := p.Cmds[0].Args[0].(*parse.FieldNode); ok && len(f.Ident) == 1 && captured[f.Ident[0]] {
					slots++
				}
			}
			walkPipe(p)
		case *parse.CommandNode:
			for _, a := range n.Args {
				walk(a)
			}
		case *parse.IfNode:
			walkPipe(n.Pipe)
			walkList(n.List)
			walkList(n.ElseList)
		case *parse.RangeNode:
			walkPipe(n.Pipe)
			walkList(n.List)
			walkList(n.ElseList)
		case *parse.WithNode:
			walkPipe(n.Pipe)
			walkList(n.List)
			walkList(n.ElseList)
		case *parse.FieldNode:
			if len(n.Ident) > 0 && captured[n.Ident[0]] {
				refs++
			}
		case *parse.DotNode, *parse.VariableNode, *parse.ChainNode, *parse.TemplateNode:
			unsafe = unsafe || len(captured) > 0
		}
	}
	walk(t.Tree.Root)
	return refs, slots, unsafe, nil
}

func renderRecipeTemplate(src string, data map[string]string) (string, error) {
	if !strings.Contains(src, "{{") {
		return src, nil
	}
	t, err := template.New("").Parse(src)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// buildRecipeSpecs renders every step with captures as sentinels. It refuses,
// before anything runs, any recipe whose captures it cannot confine to a
// single argument slot.
func buildRecipeSpecs(r *recipe.Recipe, params map[string]string, plans []recipe.StepPlan) ([]recipeStepSpec, []recipe.StepPlan, error) {
	resolved, err := r.ResolveParams(params)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range resolved {
		if strings.ContainsRune(v, 0) {
			return nil, nil, fmt.Errorf("parameter %q contains a control character", k)
		}
	}
	captured := map[string]bool{}
	specs := make([]recipeStepSpec, len(r.Steps))
	outPlans := append([]recipe.StepPlan(nil), plans...)
	for i, st := range r.Steps {
		fail := func(format string, a ...any) error {
			return fmt.Errorf("recipe cannot be run safely from the TUI: step %d (%s) %s", i+1, st.Name, fmt.Sprintf(format, a...))
		}
		if refs, _, unsafe, err := scanTemplate(st.When, captured); err != nil || refs > 0 || unsafe {
			if err != nil {
				return nil, nil, fail("%v", err)
			}
			return nil, nil, fail("has a when condition that depends on captured output")
		}
		refs, slots, unsafe, err := scanTemplate(st.Command, captured)
		if err != nil {
			return nil, nil, fail("%v", err)
		}
		if unsafe || refs != slots {
			return nil, nil, fail("uses captured output in a way that cannot be confirmed in advance")
		}
		data := make(map[string]string, len(resolved)+len(captured))
		for k, v := range resolved {
			data[k] = v
		}
		for name := range captured {
			data[name] = "\x00" + name + "\x00"
		}
		rendered, err := renderRecipeTemplate(st.Command, data)
		if err != nil {
			return nil, nil, fail("%v", err)
		}
		toks := recipe.ParseCommandArgs(rendered)
		for _, tok := range toks {
			locs := capSentinelRe.FindAllStringIndex(tok, -1)
			if len(locs) > 1 {
				return nil, nil, fail("puts two captured values in one argument")
			}
			if len(locs) == 1 && strings.HasPrefix(tok, "-") && !strings.Contains(tok[:locs[0][0]], "=") {
				return nil, nil, fail("uses captured output inside a flag name")
			}
		}
		if st.Capture != "" {
			if _, isParam := resolved[st.Capture]; isParam {
				return nil, nil, fail("captures into %q, which is also a parameter", st.Capture)
			}
			captured[st.Capture] = true
		}
		specs[i] = recipeStepSpec{name: st.Name, run: plans[i].WouldRun, toks: toks}
		outPlans[i].Command = capSentinelRe.ReplaceAllString(rendered, "{$1}")
	}
	return specs, outPlans, nil
}

// match reports whether args are exactly the confirmed step, with captured
// values only in captured slots.
func (sp recipeStepSpec) match(args []string) error {
	if len(args) != len(sp.toks) {
		return fmt.Errorf("recipe step does not match the confirmed plan")
	}
	for i, tok := range sp.toks {
		loc := capSentinelRe.FindStringIndex(tok)
		if loc == nil {
			if args[i] != tok {
				return fmt.Errorf("recipe step does not match the confirmed plan")
			}
			continue
		}
		prefix, suffix := tok[:loc[0]], tok[loc[1]:]
		a := args[i]
		if len(a) <= len(prefix)+len(suffix) || !strings.HasPrefix(a, prefix) || !strings.HasSuffix(a, suffix) {
			return fmt.Errorf("recipe step does not match the confirmed plan")
		}
		val := a[len(prefix) : len(a)-len(suffix)]
		if strings.Contains(val, "<no value>") || strings.IndexFunc(val, unicode.IsControl) >= 0 ||
			(prefix == "" && strings.HasPrefix(val, "-")) {
			return fmt.Errorf("captured value is not acceptable in the confirmed plan")
		}
	}
	return nil
}

// checkRecipePolicy applies RecipeStepPolicy to every step that will run. It
// returns whether all of them are read-only, and records each step's path.
func checkRecipePolicy(sess *session.Session, specs []recipeStepSpec) (readOnly bool, err error) {
	ran := 0
	readOnly = true
	for i := range specs {
		sp := &specs[i]
		if !sp.run {
			continue
		}
		ran++
		path, err := RecipeStepPolicy(sess, sp.toks)
		if err != nil {
			return false, fmt.Errorf("step %d (%s): %w", i+1, sp.name, err)
		}
		for _, tok := range sp.toks[:len(strings.Fields(path))-1] {
			if capSentinelRe.MatchString(tok) {
				return false, fmt.Errorf("step %d (%s): captured output cannot be part of the command", i+1, sp.name)
			}
		}
		sp.path = path
		if class, _ := sess.Class(path); class != "read-only" {
			readOnly = false
		}
	}
	return readOnly && ran > 0, nil
}

// planStepLines renders "N. name: command args" with secret values redacted by
// the session's redaction (session.NewAction), and captured slots shown as {name}.
func planStepLines(specs []recipeStepSpec) string {
	var b strings.Builder
	for i, sp := range specs {
		line := fmt.Sprintf("  %d. %s: %s", i+1, sp.name, redactedCommand(sp.toks))
		if !sp.run {
			line += " (skipped: when condition is false)"
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func redactedCommand(toks []string) string {
	type slot struct{ key, prefix string }
	fields := map[string]any{}
	out := make([]string, len(toks))
	slots := map[int]slot{}
	flag := ""
	for i, tok := range toks {
		tok = capSentinelRe.ReplaceAllString(tok, "{$1}")
		switch {
		case strings.HasPrefix(tok, "-") && len(tok) > 1:
			name, val, hasEq := strings.Cut(tok, "=")
			if hasEq {
				k := fmt.Sprintf("%03d %s", i, name)
				fields[k], slots[i] = val, slot{k, name + "="}
				flag = ""
			} else {
				out[i], flag = tok, tok
			}
		default:
			label := "arg"
			if flag != "" {
				label = flag
			}
			k := fmt.Sprintf("%03d %s", i, label)
			fields[k], slots[i] = tok, slot{k, ""}
			flag = ""
		}
	}
	payload, _ := json.Marshal(fields)
	preview := session.NewAction([]string{"jc", "recipe", "run"}, nil, payload).Preview
	var red map[string]any
	if _, rest, ok := strings.Cut(preview, "\nFields: "); ok {
		body, _, _ := strings.Cut(rest, "\nSHA-256: ")
		_ = json.Unmarshal([]byte(body), &red)
	}
	idx := make([]int, 0, len(slots))
	for i := range slots {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		sl := slots[i]
		v, ok := red[sl.key]
		if !ok {
			v = "[hidden]" // never show a value the redactor did not return
		}
		out[i] = sl.prefix + fmt.Sprint(v)
	}
	return strings.Join(out, " ")
}
