package screen

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// formWrite is the reviewed write built from the current field values.
type formWrite struct {
	action  session.Action
	body    map[string]any
	before  []byte
	changed int // fields that differ from the loaded object (edit) or were filled (create)
}

// build turns the validated fields into the write. Unchanged values (edit),
// blank optional values and untouched bools (create) are omitted.
func (f *FormScreen) build() (formWrite, error) {
	body := map[string]any{}
	before := map[string]any{}
	for _, ff := range f.fields {
		if ff.def.Name == "password_confirm" {
			continue // not an API field
		}
		switch ff.def.Type {
		case "bool":
			cur := strconv.FormatBool(ff.boolVal)
			if f.mode == "edit" && (cur == ff.original || (ff.original == "" && !ff.boolTouched)) {
				continue // unchanged, or absent from the object and never toggled
			}
			if f.mode == "create" && !ff.boolTouched {
				continue
			}
			body[ff.def.Name] = ff.boolVal
			if f.mode == "edit" && ff.original != "" {
				before[ff.def.Name] = ff.original == "true"
			}
		default:
			val := strings.TrimSpace(ff.input.Value())
			if val == "" || (f.mode == "edit" && val == ff.original) {
				continue
			}
			var v any = val
			if len(ff.enum) > 0 {
				for _, o := range ff.enum {
					if strings.EqualFold(o, val) {
						v = o
					}
				}
			}
			if ff.def.Type == "int" {
				n, err := strconv.Atoi(val)
				if err != nil {
					return formWrite{}, errors.New(ff.label + " must be a whole number")
				}
				v = n
			}
			body[ff.def.Name] = v
			if f.mode == "edit" && ff.original != "" && !ff.secret {
				before[ff.def.Name] = safe(ff.original) // tenant text, shown in the plan
			}
		}
	}
	w := formWrite{body: body, changed: len(body)}
	if f.mode == "edit" && len(body) == 0 {
		return w, nil
	}
	if f.entry.MutateBodyFunc != nil {
		w.body = f.entry.MutateBodyFunc(body)
		before = f.entry.MutateBodyFunc(before)
	}
	payload, err := json.Marshal(w.body)
	if err != nil {
		return formWrite{}, err
	}
	if w.before, err = json.Marshal(before); err != nil {
		return formWrite{}, err
	}
	target := safe(f.editID)
	if target == "" {
		target = f.entry.Key
	}
	sens := f.sensitivePaths()
	w.action = session.NewAction(f.entry.WritePath(f.verb()), []string{target}, payload, sens...)
	return w, nil
}

// sensitivePaths names, from the form's own field list, where every secret
// field lands in the payload (after the entry's body transform). It never
// guesses from the key name at preview time.
func (f *FormScreen) sensitivePaths() []string {
	var out []string
	for _, ff := range f.fields {
		if !ff.secret {
			continue
		}
		out = append(out, ff.def.Name)
		if f.entry.MutateBodyFunc != nil {
			out = append(out, leafPaths(f.entry.MutateBodyFunc(map[string]any{ff.def.Name: "\x00probe"}), nil)...)
		}
	}
	return out
}

func leafPaths(v any, path []string) []string {
	switch x := v.(type) {
	case map[string]any:
		var out []string
		for k, c := range x {
			out = append(out, leafPaths(c, append(append([]string(nil), path...), k))...)
		}
		return out
	case string:
		if x == "\x00probe" {
			return []string{strings.Join(path, ".")}
		}
	}
	return nil
}

func sameAction(a, b session.Action) bool {
	return slices.Equal(a.Argv, b.Argv) && slices.Equal(a.Targets, b.Targets) && bytes.Equal(a.Plan, b.Plan)
}

// submit validates everything, then shows the changed-fields plan. Nothing is
// written until the plan is confirmed.
func (f *FormScreen) submit() tea.Cmd {
	verb := f.verb()
	if !registryWriteAvailable(f.session, f.entry, verb) {
		return writeBlockedFlash(f.session, "no authorizable CLI path for "+verb)
	}
	f.err = ""
	if f.validateAll() > 0 {
		return nil
	}
	w, err := f.build()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	if f.mode == "edit" && len(w.body) == 0 {
		return tea.Batch(flashCmd("No changes to save", component.Info), popCmd())
	}
	if err := f.session.Check(w.action); err != nil {
		f.err = "Write blocked: " + err.Error()
		if f.session != nil {
			f.err = "Profile " + f.session.Profile() + ": " + f.err
		}
		return nil
	}
	plan := session.NewPlan(f.session, w.action, w.before, safe(f.objectName()), f.sensitivePaths()...)
	f.confirm = component.NewConfirm(f.session, plan, func(a session.Action) { f.approved = &a })
	f.sizeConfirm()
	return nil
}

func (f *FormScreen) sizeConfirm() {
	if f.confirm == nil {
		return
	}
	w, h := f.width, f.height-2
	if w <= 0 || h <= 0 {
		w, h = 80, 20
	}
	f.confirm.SetSize(w, h)
}

// objectName is the name typed in (or loaded for) the object, else its ID.
func (f *FormScreen) objectName() string {
	for _, ff := range f.fields {
		if ff.def.Name == f.entry.Schema.NameField {
			if v := strings.TrimSpace(ff.input.Value()); v != "" {
				return v
			}
		}
	}
	if f.editName != "" {
		return f.editName
	}
	return f.editID
}

// confirmKey feeds a key to the open confirmation and acts on its outcome.
func (f *FormScreen) confirmKey(msg tea.KeyMsg) tea.Cmd {
	c := f.confirm
	c.Update(msg)
	switch {
	case f.approved != nil:
		a := *f.approved
		f.approved, f.confirm = nil, nil
		return f.execute(a)
	case f.discarded:
		f.discarded, f.discarding, f.confirm = false, false, nil
		return popCmd()
	case !c.Confirming():
		asked := f.discarding
		f.confirm, f.discarding = nil, false
		if k := strings.ToLower(msg.String()); k == "y" && !asked {
			f.err = "Write not authorized; review the plan again"
		}
	}
	return nil
}

// execute runs the confirmed plan, but only if the form still says what was
// reviewed: an edit after the plan was shown must not be saved unseen.
func (f *FormScreen) execute(a session.Action) tea.Cmd {
	w, err := f.build()
	if err != nil || !sameAction(w.action, a) {
		f.err = "The form changed after the plan was shown; nothing was saved. Review it again"
		return nil
	}
	f.submitting = true
	f.err = ""
	f.generation = fetch.NextGeneration()
	gen, s := f.generation, f.session
	var spent atomic.Bool
	// Plan.Execute consumed the authorization just now; this guard keeps the
	// command single-use and re-checks policy at the moment of the write.
	guard := func() error {
		if !spent.CompareAndSwap(false, true) {
			return errors.New("write already submitted")
		}
		return s.Check(a)
	}
	e, ft := f.entry, f.fetcher
	switch {
	case f.mode == "create" && e.ClientType == tui.ClientV1:
		return ft.CreateV1(e.Key, e.ListEndpoint, w.body, gen, guard)
	case f.mode == "create" && e.ClientType == tui.ClientV2:
		return ft.CreateV2(e.Key, e.ListEndpoint, w.body, gen, guard)
	case f.mode == "edit" && e.ClientType == tui.ClientV1:
		return ft.UpdateV1(e.Key, e.ListEndpoint, f.editID, w.body, gen, guard)
	case f.mode == "edit" && e.ClientType == tui.ClientV2:
		return ft.UpdateV2(e.Key, e.ListEndpoint, f.editID, w.body, gen, guard)
	}
	f.submitting = false
	f.err = "unsupported client type"
	return nil
}

// savedName is the object's name from the server's answer, else the form's.
func (f *FormScreen) savedName(data json.RawMessage) string {
	var obj map[string]any
	if json.Unmarshal(data, &obj) == nil {
		if s, ok := obj[f.entry.Schema.NameField].(string); ok && s != "" {
			return s
		}
	}
	return f.objectName()
}
