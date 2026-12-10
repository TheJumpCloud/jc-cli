package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type routingData string
type routingScreen struct {
	name     string
	data     []string
	init     tea.Cmd
	onData   tea.Cmd
	refresh  int
	disposed bool
	scope    FrameScope
}

func (s *routingScreen) Title() string          { return s.name }
func (s *routingScreen) View() string           { return s.name }
func (s *routingScreen) Init() tea.Cmd          { return s.init }
func (s *routingScreen) Mount(scope FrameScope) { s.scope = scope }
func (s *routingScreen) Dispose()               { s.disposed = true }
func (s *routingScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case routingData:
		s.data = append(s.data, string(m))
		return s, s.onData
	case RefreshListMsg:
		s.refresh++
	}
	return s, nil
}
func routeUpdate(a *App, msg tea.Msg) tea.Cmd { _, cmd := a.Update(msg); return cmd }
func routeDrain(a *App, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	m := cmd()
	if b, ok := m.(tea.BatchMsg); ok {
		for _, c := range b {
			routeDrain(a, c)
		}
		return
	}
	if m != nil {
		routeDrain(a, routeUpdate(a, m))
	}
}
func TestRoutingCoveredAndStale(t *testing.T) {
	first := &routingScreen{name: "same", init: func() tea.Msg { return routingData("first") }}
	a := NewApp(first)
	delayed := a.Init()
	second := &routingScreen{name: "same"}
	routeDrain(a, routeUpdate(a, PushScreenMsg{Screen: second}))
	routeDrain(a, routeUpdate(a, delayed()))
	if len(first.data) != 1 || len(second.data) != 0 {
		t.Fatalf("misrouted: %v %v", first.data, second.data)
	}
	stale := second.scope.Wrap(routingData("stale"))
	routeDrain(a, routeUpdate(a, PopScreenMsg{}))
	routeDrain(a, routeUpdate(a, stale))
	if !second.disposed || len(second.data) != 0 {
		t.Fatal("unmounted frame received result")
	}
	replacement := &routingScreen{name: "same"}
	routeDrain(a, routeUpdate(a, ReplaceScreenMsg{Screen: replacement}))
	routeDrain(a, routeUpdate(a, first.scope.Wrap(routingData("late"))))
	if len(replacement.data) != 0 || !first.disposed || first.scope == replacement.scope {
		t.Fatal("replacement reused identity")
	}
}
func TestRoutingCoveredTransitionDeferred(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	owner := &routingScreen{name: "owner", onData: func() tea.Msg { return PopScreenMsg{} }}
	routeDrain(a, routeUpdate(a, PushScreenMsg{Screen: owner}))
	help := &routingScreen{name: "Help"}
	routeDrain(a, routeUpdate(a, PushScreenMsg{Screen: help}))
	routeDrain(a, routeUpdate(a, owner.scope.Wrap(routingData("done"))))
	if a.nav.Current() != help {
		t.Fatal("covered frame popped help")
	}
	routeDrain(a, routeUpdate(a, PopScreenMsg{}))
	if a.nav.Depth() != 1 {
		t.Fatal("deferred pop was not applied to owner")
	}
}
func TestRoutingBatchPopRefreshEitherOrder(t *testing.T) {
	for _, popFirst := range []bool{false, true} {
		root := &routingScreen{name: "root"}
		a := NewApp(root)
		owner := &routingScreen{name: "owner"}
		routeDrain(a, routeUpdate(a, PushScreenMsg{Screen: owner}))
		pop := func() tea.Msg { return PopScreenMsg{} }
		refresh := func() tea.Msg { return RefreshListMsg{} }
		flash := func() tea.Msg { return FlashMsg{Text: "done"} }
		var batch tea.Cmd
		if popFirst {
			batch = tea.Batch(pop, refresh, flash)
		} else {
			batch = tea.Batch(flash, refresh, pop)
		}
		m := scopeUpdateCmd(owner.scope, batch)().(tea.BatchMsg)
		for _, c := range m {
			routeUpdate(a, c())
		}
		if a.nav.Depth() != 1 || root.refresh != 1 || a.statusBar.Flash != "done" {
			t.Fatalf("order %v depth=%d refresh=%d flash=%q", popFirst, a.nav.Depth(), root.refresh, a.statusBar.Flash)
		}
	}
}
func TestRoutingNestedBatchAndEngine(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	scope := a.currentScope()
	calls := 0
	cmd := tea.Batch(func() tea.Msg { calls++; return tea.Quit() }, tea.Batch(func() tea.Msg { calls++; return routingData("a") }, func() tea.Msg { calls++; return routingData("b") }))
	outer := scopeUpdateCmd(scope, cmd)().(tea.BatchMsg)
	q := outer[0]().(groupMsg)
	if _, ok := q.msg.(tea.QuitMsg); !ok {
		t.Fatal("quit altered")
	}
	nested := outer[1]().(groupMsg)
	r := scopeResult(scope, nested.msg)
	if _, ok := r.(tea.BatchMsg); !ok {
		t.Fatal("nested batch altered")
	}
	if calls != 1 {
		t.Fatalf("commands rerun: %d", calls)
	}
}

func TestRoutingSequencePreservesEngine(t *testing.T) {
	a := NewApp(&routingScreen{name: "root"})
	cmd := tea.Sequence(func() tea.Msg { return routingData("first") }, func() tea.Msg { return tea.Quit() })
	msg := scopeCmd(a.currentScope(), cmd)()
	if msg == nil {
		t.Fatal("sequence swallowed")
	}
}
