package component

import (
	"fmt"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// Confirm owns all keys while active. Call Invalidate on leave, edit or switch.
// A plan confirmation executes only through the session bound to the plan.
type Confirm struct {
	plan                  *session.Plan
	session               *session.Session
	details               session.Details
	callback              func(session.Action)
	simple                func()
	active, matched       bool
	input                 string
	offset, width, height int
}

func NewConfirm(s *session.Session, p *session.Plan, affirmative func(session.Action)) *Confirm {
	c := &Confirm{session: s, plan: p, callback: affirmative, active: p != nil}
	if p != nil {
		c.details = p.Details()
	}
	return c
}

// NewSimpleConfirm is for local operations such as discard or overwrite only.
// It has no target, org or count, so none is rendered.
func NewSimpleConfirm(question string, affirmative func()) *Confirm {
	return &Confirm{details: session.Details{Verb: question, Class: "local"}, simple: affirmative, active: true}
}

// Phase is where a confirmation stands.
type Phase int

const (
	PhaseDone   Phase = iota // closed: confirmed, cancelled or invalidated
	PhaseTyping              // the typed phrase is still required; printable keys are text
	PhaseArmed               // y confirms, n or esc cancels
)

// Phase reports the confirmation's state, so callers never read the view text.
func (c *Confirm) Phase() Phase {
	switch {
	case !c.active:
		return PhaseDone
	case c.details.Phrase != "" && !c.matched:
		return PhaseTyping
	}
	return PhaseArmed
}

func (c *Confirm) Confirming() bool          { return c.active }
func (c *Confirm) SetSize(width, height int) { c.width = width; c.height = height }
func (c *Confirm) Invalidate() {
	if c.plan != nil {
		c.plan.Invalidate()
	}
	c.active = false
	c.input = ""
}

// Update consumes every key, including keys that have no effect.
func (c *Confirm) Update(msg tea.KeyMsg) {
	if !c.active {
		return
	}
	switch msg.String() {
	case "esc":
		c.Invalidate()
		return
	case "up", "pgup":
		if c.offset > 0 {
			c.offset--
		}
		return
	case "down", "pgdown":
		c.offset++
		return
	}
	if c.Phase() == PhaseTyping {
		switch msg.String() {
		case "enter":
			c.matched = c.input == c.details.Phrase
		case "backspace", "ctrl+h":
			r := []rune(c.input)
			if len(r) > 0 {
				c.input = string(r[:len(r)-1])
			}
		default:
			// Terminals send space as KeySpace, not KeyRunes.
			if msg.Type == tea.KeySpace {
				c.input += " "
			} else if msg.Type == tea.KeyRunes {
				for _, r := range msg.Runes {
					if !unicode.IsControl(r) && len(c.input) < 4096 {
						c.input += string(r)
					}
				}
			}
		}
		return
	}
	// Only a lowercase y confirms: Y is a different key elsewhere (copy CLI) and
	// must never arm a write. N cancels in either case.
	switch msg.String() {
	case "n", "N":
		c.Invalidate()
	case "y":
		c.active = false
		if c.plan != nil {
			_ = c.plan.Execute(c.session, c.callback)
		} else if c.simple != nil {
			c.simple()
		}
	}
}

func (c *Confirm) View() string {
	if !c.active {
		return ""
	}
	decision := "y: confirm | n/esc: cancel"
	if c.Phase() == PhaseTyping {
		decision = fmt.Sprintf("Type %s then enter (%d characters) | esc: cancel", singleLine(c.details.Phrase), len([]rune(c.input)))
	}
	return (PlanView{Details: c.details, Width: c.width, Height: c.height, Offset: c.offset, Decision: decision}).View()
}
