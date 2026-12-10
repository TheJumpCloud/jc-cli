package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"reflect"
	"testing"
)

func runReplay(a *App, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	v := reflect.ValueOf(msg)
	if v.IsValid() && v.Kind() == reflect.Slice && v.Type().Name() == "sequenceMsg" {
		for i := 0; i < v.Len(); i++ {
			runReplay(a, v.Index(i).Interface().(tea.Cmd))
		}
		return
	}
	if msg != nil {
		runReplay(a, routeUpdate(a, msg))
	}
}
func TestRoutingCoveredEditorRunsOnceOnReveal(t *testing.T) {
	root := &routingScreen{name: "root"}
	a := NewApp(root)
	routeUpdate(a, PushScreenMsg{Screen: &routingScreen{name: "cover"}})
	calls := 0
	routeUpdate(a, root.scope.Wrap(ScopedEngineMsg{Command: func(scope FrameScope) tea.Cmd { calls++; return nil }}))
	if calls != 0 {
		t.Fatal("editor launched while covered")
	}
	runReplay(a, routeUpdate(a, PopScreenMsg{}))
	if calls != 1 {
		t.Fatalf("editor launches = %d", calls)
	}
}
func TestRoutingPendingReplayOrder(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	owner := &routingScreen{name: "owner"}
	routeUpdate(a, PushScreenMsg{Screen: owner})
	routeUpdate(a, PushScreenMsg{Screen: &routingScreen{name: "cover"}})
	routeUpdate(a, owner.scope.Wrap(PopScreenMsg{}))
	routeUpdate(a, owner.scope.Wrap(PushScreenMsg{Screen: &routingScreen{name: "late"}}))
	runReplay(a, routeUpdate(a, PopScreenMsg{}))
	if a.nav.Depth() != 1 || a.nav.Current().Title() != "root" {
		t.Fatal("pending pop must precede stale push")
	}
}
func TestRoutingFramesKeepDistinctScopes(t *testing.T) {
	root := &routingScreen{name: "root"}
	a := NewApp(root)
	first := root.scope
	child := &routingScreen{name: "child"}
	routeUpdate(a, PushScreenMsg{Screen: child})
	if first == child.scope || a.nav.frames[0].scope != first || a.nav.frames[1].scope != child.scope {
		t.Fatal("frame scopes not associated with screens")
	}
	routeUpdate(a, PopScreenMsg{})
	if a.currentScope() != first {
		t.Fatal("root scope changed on pop")
	}
}
func TestRoutingCoveredRecipeCompletion(t *testing.T) {
	recipe := &routingScreen{name: "recipe"}
	a := NewApp(recipe)
	routeUpdate(a, PushScreenMsg{Screen: &routingScreen{name: "cover"}})
	routeUpdate(a, recipe.scope.Wrap(routingData("completed")))
	if len(recipe.data) != 1 || recipe.data[0] != "completed" || a.nav.Current().Title() != "cover" {
		t.Fatal("completion did not reach covered recipe")
	}
}
