package tui

import (
	"reflect"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"
)

// FrameScope identifies one mount in one application session. It can safely be
// copied into callbacks and goroutines; Wrap does not touch the model.
type FrameScope struct{ epoch, id uint64 }

type routedMsg struct {
	scope  FrameScope
	msg    tea.Msg
	intent bool
}

type commandGroup struct {
	remaining    int
	transitioned bool
	intent       bool
}
type groupMsg struct {
	group *commandGroup
	scope FrameScope
	msg   tea.Msg
}

func groupCmd(g *commandGroup, scope FrameScope, cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg { return groupMsg{g, scope, cmd()} }
}

func (s FrameScope) Wrap(msg tea.Msg) tea.Msg {
	if s.id == 0 || msg == nil {
		return msg
	}
	return routedMsg{scope: s, msg: msg}
}

// UnwrapMsg opens one application routing envelope.
func UnwrapMsg(msg tea.Msg) (tea.Msg, FrameScope, bool) {
	switch m := msg.(type) {
	case routedMsg:
		return m.msg, m.scope, true
	case groupMsg:
		return m.msg, m.scope, true
	default:
		return msg, FrameScope{}, false
	}
}

// ReleaseGroupMsg returns a group member without its payload.
func ReleaseGroupMsg(msg tea.Msg) (tea.Msg, bool) {
	m, ok := msg.(groupMsg)
	if !ok {
		return nil, false
	}
	m.msg = nil
	return m, true
}

// ScopedEngineMsg defers an engine command until its originating frame is active.
// Its callback must wrap its results with the supplied scope.
type ScopedEngineMsg struct{ Command func(FrameScope) tea.Cmd }

// FrameLifecycle is optional. Mount happens before sizing and Init; Cover and
// Reveal run on the update loop; Dispose releases resources on unmount.
type FrameLifecycle interface {
	Mount(FrameScope)
	Cover() tea.Cmd
	Reveal() tea.Cmd
	Dispose()
}

type frameMounter interface{ Mount(FrameScope) }
type frameCoverer interface{ Cover() tea.Cmd }
type frameRevealer interface{ Reveal() tea.Cmd }
type frameDisposer interface{ Dispose() }

var nextEpoch atomic.Uint64

func scopeCmd(scope FrameScope, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg { return scopeResult(scope, cmd()) }
}

func scopeUpdateCmd(scope FrameScope, cmd tea.Cmd) tea.Cmd {
	return scopeUpdateIntentCmd(scope, cmd, false)
}

func scopeUpdateIntentCmd(scope FrameScope, cmd tea.Cmd, intent bool) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			g := &commandGroup{remaining: len(batch), intent: intent}
			out := make(tea.BatchMsg, len(batch))
			for i, child := range batch {
				out[i] = groupCmd(g, scope, child)
			}
			return out
		}
		result := scopeResult(scope, msg)
		if r, ok := result.(routedMsg); ok {
			r.intent = intent
			return r
		}
		return result
	}
}

func scopeResult(scope FrameScope, msg tea.Msg) tea.Msg {
	if msg == nil {
		return nil
	}
	if _, ok := msg.(routedMsg); ok {
		return msg
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		out := make(tea.BatchMsg, len(batch))
		for i, cmd := range batch {
			out[i] = scopeCmd(scope, cmd)
		}
		return out
	}
	// Bubble Tea's sequence and engine messages are private. Rebuild sequences
	// with scoped children; pass all other engine messages through unchanged.
	t := reflect.TypeOf(msg)
	if t.PkgPath() == "github.com/charmbracelet/bubbletea" {
		if t.Kind() == reflect.Slice && t.Name() == "sequenceMsg" {
			v := reflect.ValueOf(msg)
			cmds := make([]tea.Cmd, v.Len())
			for i := range cmds {
				cmds[i] = scopeCmd(scope, v.Index(i).Interface().(tea.Cmd))
			}
			return tea.Sequence(cmds...)()
		}
		return msg
	}
	return scope.Wrap(msg)
}
