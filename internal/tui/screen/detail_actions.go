package screen

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/graph"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	"github.com/TheJumpCloud/jc-cli/internal/tui/binding"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	tea "github.com/charmbracelet/bubbletea"
)

// Detail actions: one "Actions" chooser (A, or .) over the supported-action
// provider, plus D on the Associations tab for removing a link.
//
// Design: a per-action key would collide with the built-in keys and grow with
// every adapter, so there is exactly one advertised key. It opens a small
// PickList of what actions.For offers for this object; an action that needs a
// second object (bind, add to group, run) then opens the target list as a
// picker. Every path is plan, then confirm (typed for destructive classes),
// then Run; the result is a flash whose severity says what was actually
// acknowledged (queued is never "done").

// actionChoice is one chooser row: an action and, for one that needs a second
// object, the kind of object it will ask for.
type actionChoice struct {
	act  actions.Action
	kind string
}

func (c actionChoice) id() string { return c.act.Name + ":" + c.kind }

// label is plain text: the destructive marker must survive without color.
func (c actionChoice) label() string {
	l := safe(c.act.Label)
	if c.kind != "" {
		l += ": " + tui.AssocTargetLabel(graph.APITarget(c.kind))
	}
	if c.act.Destructive {
		l += "  [destructive]"
	}
	return l
}

// actionChoices are the actions the chooser offers for one object. Delete and
// unbind are not offered here: D owns delete on Fields and removing a link on
// Associations, each with the object or the link in front of the user.
func actionChoices(s *session.Session, resource, id string) []actionChoice {
	var out []actionChoice
	for _, a := range actions.For(s, resource, []string{id}) {
		if a.Name == "delete" || a.Name == "unbind" {
			continue
		}
		if len(a.TargetKinds) == 0 {
			out = append(out, actionChoice{act: a})
			continue
		}
		seen := map[string]bool{}
		for _, k := range a.TargetKinds {
			api := graph.APITarget(k)
			if _, ok := targetEntry(k); !ok || seen[api] {
				continue
			}
			seen[api] = true
			out = append(out, actionChoice{act: a, kind: k})
		}
	}
	return out
}

// targetEntry is the registry entry that lists objects of a target kind.
func targetEntry(kind string) (tui.ResourceEntry, bool) {
	key := tui.RegistryKeyForGraphType(graph.APITarget(kind))
	e, ok := tui.RegistryByKey()[key]
	return e, ok && key != ""
}

// --- provider adapter ---

// ActionsProvider adapts the session's supported-action provider to the detail
// hook: one advertised "A" binding when the object has at least one action, and
// nothing without a provider, without a writable session, or for an object no
// adapter covers. `jc tui` installs it as screen.DetailActions.
func ActionsProvider(s *session.Session) DetailActionProvider { return actionsAdapter{s} }

type actionsAdapter struct{ s *session.Session }

// detailOpenActionsMsg asks the detail screen showing id to open its chooser.
type detailOpenActionsMsg struct{ id string }

func (a actionsAdapter) DetailBindings(obj DetailObject) []binding.Binding {
	if len(actionChoices(a.s, obj.ResourceKey, obj.ID)) == 0 {
		return nil
	}
	open := func() tea.Cmd { id := obj.ID; return func() tea.Msg { return detailOpenActionsMsg{id: id} } }
	return []binding.Binding{
		adv(groupAct, 72, "A", "actions", []string{"A"}, open, nil),
		hid(open, nil, "."),
	}
}

// --- state ---

// detailRefreshLinksMsg: the links of one target type changed; read them again.
type detailRefreshLinksMsg struct{ target string }

type detailActionPreviewMsg struct {
	gen   int64
	act   actions.Action
	what  string
	label string
	link  string
	plan  *session.Plan
	err   error
}

type detailActionResultMsg struct {
	gen  int64
	what string
	link string // the target type of a removed link; its cached rows are stale
	res  actions.Result
	err  error
}

// actionPick is a target chosen in the picker, consumed when the detail screen
// is revealed again.
type actionPick struct {
	choice   actionChoice
	id, name string
}

// inflight is any write in progress: back, edit and delete only explain.
func (d *DetailScreen) inflight() bool { return d.deleting || d.actRunning }

// actBusy is an action being reviewed or run.
func (d *DetailScreen) actBusy() bool { return d.actPreviewing || d.actRunning }

func (d *DetailScreen) inflightText() string {
	if d.actRunning {
		return "Action in progress, wait for it to finish"
	}
	return "Delete in progress, wait for it to finish"
}

func (d *DetailScreen) closeActions() {
	d.chooser, d.actPick = nil, nil
	if d.actCancel != nil && !d.actRunning {
		d.actCancel()
	}
	d.actPreviewing = false
}

func (d *DetailScreen) openChooser() tea.Cmd {
	switch {
	case d.data == nil || d.confirming || d.exporting || d.chooser != nil:
		return nil
	case d.inflight() || d.actPreviewing:
		return teach(d.inflightText())()
	case !writable(d.session):
		return writeBlockedFlash(d.session, "")
	}
	items := actionChoices(d.session, d.entry.Key, d.id)
	if len(items) == 0 {
		return teach("No actions are available for this " + strings.ToLower(d.kind()))()
	}
	pl := component.NewPickList(component.PickListOptions[actionChoice]{
		ID: actionChoice.id, Search: actionChoice.label, Render: actionChoice.label, Noun: "actions",
	})
	pl.SetItems(items)
	d.chooser = pl
	return nil
}

// chooserBindings: the chooser owns every key. Its filter is not offered (the
// list is short), so j and k are always movement.
func (d *DetailScreen) chooserBindings() []binding.Binding {
	h := map[string]binding.Binding{}
	for _, b := range d.chooser.Bindings() {
		h[b.Key.Keys()[0]] = b
	}
	// j and k wrap at the ends, so they always do something on a list of two or more.
	step := func(move, wrap string) func() tea.Cmd {
		return func() tea.Cmd {
			before, _ := d.chooser.Selected()
			h[move].Handler()
			if now, _ := d.chooser.Selected(); now.id() == before.id() {
				h[wrap].Handler()
			}
			return nil
		}
	}
	var out []binding.Binding
	if _, ok := h["j"]; ok {
		out = append(out,
			adv(groupNav, 90, "j/k", "move", h["j"].Key.Keys(), step("j", "g"), nil),
			hid(step("k", "G"), nil, h["k"].Key.Keys()...),
			hid(h["g"].Handler, nil, h["g"].Key.Keys()...),
			hid(h["G"].Handler, nil, h["G"].Key.Keys()...),
			// Not the list's OnEnter: that wraps the intent event and the callback in a batch.
			adv(groupAct, 95, "enter", "choose", []string{"enter"}, func() tea.Cmd {
				if c, ok := d.chooser.Selected(); ok {
					return d.chooseAction(c)
				}
				return nil
			}, nil))
	}
	return append(out, adv(groupAct, 80, "esc", "cancel", []string{"esc"}, func() tea.Cmd { d.chooser = nil; return nil }, nil))
}

func (d *DetailScreen) chooserView(top []string, w int) string {
	top = append(top, style.Subtitle.Render(cellTrunc("Actions for "+strings.ToLower(d.kind())+" "+safe(d.deleteLabel()), w)))
	d.chooser.Width, d.chooser.Height = w, 12
	if d.height > 0 {
		d.chooser.Height = max(d.height-len(top), 1)
	}
	return strings.Join(append(top, d.chooser.View()), "\n")
}

// chooseAction runs when Enter is pressed in the chooser.
func (d *DetailScreen) chooseAction(c actionChoice) tea.Cmd {
	d.chooser = nil
	if c.kind == "" {
		return d.startPreview(c.act, c.act.Label, c.label(), "")
	}
	e, ok := targetEntry(c.kind)
	if !ok {
		return flashCmd("No list to choose a "+safe(c.kind)+" from", component.Warn)
	}
	picker := NewListPickerForDestination(e, session.Destination{Resource: e.Key}, func(id, name string) tea.Cmd {
		// Runs inside the picker's Update: record the choice, then let the
		// picker go. Reveal (below) starts the review once this screen is back.
		d.actPick = &actionPick{choice: c, id: id, name: name}
		return popCmd()
	})
	return func() tea.Msg { return tui.PushScreenMsg{Screen: picker} }
}

// Reveal starts the review of an action whose target was just picked.
func (d *DetailScreen) Reveal() tea.Cmd {
	p := d.actPick
	d.actPick = nil
	if p == nil || d.data == nil {
		return nil
	}
	who := safe(p.name)
	if who == "" {
		who = safe(p.id)
	}
	act := p.choice.act.WithTarget(actions.Target{Kind: p.choice.kind, ID: p.id})
	return d.startPreview(act, p.choice.act.Label, p.choice.label()+" ("+who+")", "")
}

// startPreview reads what the action needs and builds its plan. It writes
// nothing; the plan then goes to the confirmation.
func (d *DetailScreen) startPreview(act actions.Action, label, caption, link string) tea.Cmd {
	if act.Preview == nil {
		return writeBlockedFlash(d.session, "this action has no review step")
	}
	d.actGen = fetch.NextGeneration()
	gen := d.actGen
	d.actPreviewing, d.actLabel, d.err = true, label, ""
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	d.actCancel = cancel
	return tea.Batch(d.spinner.Tick, func() tea.Msg {
		plan, err := act.Preview(ctx)
		return detailActionPreviewMsg{gen: gen, act: act, what: caption, label: label, link: link, plan: plan, err: err}
	})
}

func (d *DetailScreen) actionPreviewed(m detailActionPreviewMsg) tea.Cmd {
	d.actPreviewing = false
	if d.actCancel != nil {
		d.actCancel()
	}
	if m.err != nil || m.plan == nil {
		err := m.err
		if err == nil {
			err = fmt.Errorf("no plan was produced")
		}
		return d.actionFailed("Review failed", err.Error())
	}
	d.confirm = component.NewConfirm(d.session, m.plan, func(a session.Action) { d.runAction(m.act, m.label, m.link, a) })
	d.exporting = false // the review owns the next key
	d.confirmCaption, d.confirmVerb = safe(m.what), "confirm"
	d.confirm.SetSize(max(d.width, 80), max(d.height-4, 12))
	d.confirming = true
	return nil
}

// runAction is the confirmation callback for an action, run only after the plan
// was authorized for the exact reviewed action.
func (d *DetailScreen) runAction(act actions.Action, label, link string, a session.Action) {
	d.ran = true
	if len(a.Targets) != 1 || a.Targets[0] != d.id {
		d.pending = d.writeBlocked(fmt.Errorf("the target changed after review; plan again"))
		return
	}
	d.actGen = fetch.NextGeneration()
	gen := d.actGen
	d.actRunning, d.actLabel, d.err = true, label, ""
	ctx, cancel := context.WithCancel(context.Background())
	d.actCancel = cancel
	d.pending = tea.Batch(d.spinner.Tick, func() tea.Msg {
		res, err := act.Run(ctx, a)
		return detailActionResultMsg{gen: gen, what: label, link: link, res: res, err: err}
	})
}

// actionFailed shows a failure as a banner and a toast. why is raw text.
func (d *DetailScreen) actionFailed(what, why string) tea.Cmd {
	d.errWhat, d.err = what, why
	return flashCmd(what+": "+safe(why), component.Error)
}

// actionDone turns a Result into what the user sees. The wording says what
// JumpCloud acknowledged: only "applied" reads as done.
func (d *DetailScreen) actionDone(m detailActionResultMsg) tea.Cmd {
	d.actRunning = false
	if d.actCancel != nil {
		d.actCancel()
	}
	res := m.res
	status := res.Status
	if status == "" {
		status = actions.StatusFailed
	}
	var failures []string
	for _, f := range res.Failed {
		failures = append(failures, safe(f.ID)+": "+safe(f.Error))
	}
	if m.err != nil && len(failures) == 0 {
		failures = append(failures, safe(m.err.Error()))
	}
	sev, word := component.Error, "failed"
	switch status {
	case actions.StatusApplied:
		sev, word = component.Success, "applied"
	case actions.StatusAccepted:
		sev, word = component.Info, "accepted, not verified"
	case actions.StatusQueued:
		sev, word = component.Info, "queued, not yet run"
	case actions.StatusPartial:
		sev, word = component.Warn, "partly applied"
	case actions.StatusUnverified:
		sev, word = component.Warn, "not confirmed"
	}
	text := fmt.Sprintf("%s %s: %s", safe(m.what), safe(d.deleteLabel()), word)
	if status != actions.StatusApplied {
		if msg := safe(res.Message); msg != "" && len(failures) == 0 {
			text += ". " + msg
		}
	}
	if len(failures) > 0 {
		d.errWhat, d.err = m.what+" failed", strings.Join(failures, "; ")
		text += ". " + strings.Join(failures, "; ")
	}
	cmds := []tea.Cmd{flashCmd(text, sev)}
	if status != actions.StatusFailed {
		if m.link != "" {
			// The object is unchanged; only its link list is stale.
			link := m.link
			cmds = append(cmds, func() tea.Msg { return detailRefreshLinksMsg{target: link} })
		} else {
			cmds = append(cmds, func() tea.Msg { return tui.RefreshListMsg{} })
		}
	}
	return tea.Batch(cmds...)
}

// --- remove link (Associations tab) ---

// selectedLink is the unbind action for the row under the cursor, bound to that
// row's object. ok is false when there is no row, no provider, no write
// permission, or this relationship is not a graph link (group membership is
// managed through the group, not through unbind).
func (d *DetailScreen) selectedLink() (act actions.Action, what string, ok bool) {
	row := d.assocTable.SelectedRow()
	if row == nil || d.assocLoading || len(d.assocTargets) == 0 {
		return act, "", false
	}
	id := component.ExtractID(row, "id")
	target := d.assocTargets[d.assocTargetIdx]
	for _, a := range actions.For(d.session, d.entry.Key, []string{d.id}) {
		if a.Name == "unbind" && slices.Contains(a.TargetKinds, target) {
			name := d.assocNames[id]
			if name == "" {
				name = component.ExtractName(row, "name")
			}
			if name == "" {
				name = id
			}
			what = fmt.Sprintf("Remove link: %s %s and %s %s", strings.ToLower(d.kind()), safe(d.deleteLabel()),
				strings.ToLower(tui.AssocTargetLabel(target)), safe(name))
			return a.WithTarget(actions.Target{Kind: target, ID: id}), what, id != ""
		}
	}
	return act, "", false
}

// removeLink plans removing the selected association. It never deletes either object.
func (d *DetailScreen) removeLink() tea.Cmd {
	act, what, ok := d.selectedLink()
	if !ok {
		return d.removeLinkBlocked()
	}
	return d.startPreview(act, "Remove link", what, d.assocTargets[d.assocTargetIdx])
}

// removeLinkBlocked explains why D does nothing here, and that it never deletes.
func (d *DetailScreen) removeLinkBlocked() tea.Cmd {
	switch {
	case d.inflight() || d.actPreviewing:
		return teach(d.inflightText())()
	case !writable(d.session):
		return writeBlockedFlash(d.session, "")
	case d.assocTable.SelectedRow() == nil:
		return teach("Remove link: select an association first (D never deletes the object)")()
	}
	return teach("Remove link is not available for this relationship (D never deletes the object)")()
}
