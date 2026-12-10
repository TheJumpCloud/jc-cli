package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"testing"
)

func TestRoutingBatchTransitionImmediate(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	owner := &routingScreen{name: "owner"}
	routeDrain(a, routeUpdate(a, PushScreenMsg{Screen: owner}))
	cmd := scopeUpdateCmd(owner.scope, tea.Batch(func() tea.Msg { return PopScreenMsg{} }, func() tea.Msg { return RefreshListMsg{} }))
	batch := cmd().(tea.BatchMsg)
	routeUpdate(a, batch[0]())
	if a.nav.Depth() != 1 {
		t.Fatal("pop waited for sibling")
	}
}

func TestRoutingEmptyNestedBatchCompletes(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	owner := &routingScreen{name: "owner"}
	routeDrain(a, routeUpdate(a, PushScreenMsg{Screen: owner}))
	g := &commandGroup{remaining: 2}
	routeUpdate(a, groupMsg{g, owner.scope, PopScreenMsg{}})
	routeUpdate(a, groupMsg{g, owner.scope, tea.BatchMsg{}})
	if a.nav.Depth() != 1 {
		t.Fatal("nested empty batch prevented pop")
	}
}
