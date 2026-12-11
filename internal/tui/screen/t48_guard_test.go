package screen

import (
	"context"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// runAction must refuse a confirmed action whose target is not the object this
// detail is showing: nothing starts, no write is queued, a blocked notice is set.
func TestT48RunActionRefusesSwappedTarget(t *testing.T) {
	te := t47Mount(t, "", true, nil)
	d := te.det
	runs := 0
	act := actions.Action{Run: func(context.Context, session.Action) (actions.Result, error) {
		runs++
		return actions.Result{Status: actions.StatusApplied}, nil
	}}
	const other = "bbb222bbb222bbb222bbb222"
	for _, targets := range [][]string{{other}, {d.id, other}, nil} {
		d.pending, d.actRunning = nil, false
		d.runAction(act, "Lock account", "", session.NewAction([]string{"jc", "users", "lock"}, targets, []byte(`{}`)))
		if d.actRunning || runs != 0 {
			t.Fatalf("targets %v: action started (running=%v runs=%d)", targets, d.actRunning, runs)
		}
		if d.pending == nil {
			t.Fatalf("targets %v: no blocked notice for the refused action", targets)
		}
	}
	// control: the shown object starts the action
	d.pending, d.actRunning = nil, false
	d.runAction(act, "Lock account", "", session.NewAction([]string{"jc", "users", "lock"}, []string{d.id}, []byte(`{}`)))
	if !d.actRunning {
		t.Fatal("the matching target was refused")
	}
	if w := te.wire.writes(); len(w) != 0 {
		t.Fatalf("writes: %v", w)
	}
}
