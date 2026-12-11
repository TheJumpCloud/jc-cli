// Package actions defines the screen-independent interface for supported writes.
//
// A screen asks Of(session).For(resource, ids) which operations are available,
// calls Action.Preview (reads only, never writes) to get a *session.Plan, shows
// it through component.NewConfirm, and runs the confirmed Action through
// Action.Run (or Action.Execute when it drives the plan itself). Nothing here
// shells out, parses command output or reads global flags at execute time.
package actions

import (
	"context"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// Provider returns only operations available for the given stable resource IDs.
// A missing provider means that no operations are available.
type Provider interface {
	For(resource string, ids []string) []Action
}

// Of returns the provider installed on s, or nil.
func Of(s *session.Session) Provider {
	p, _ := s.Actions().(Provider)
	return p
}

// For is Of(s).For with the nil-provider case folded in: no provider, no actions.
func For(s *session.Session, resource string, ids []string) []Action {
	if p := Of(s); p != nil {
		return p.For(resource, ids)
	}
	return nil
}

// Target is an explicit second object some operations need: the device or
// device group for "run command", the group for "add to group", the other end
// of an association. ID must be a 24-character hex ID.
type Target struct{ Kind, ID string }

// Result states what JumpCloud acknowledged, never more. Queued means the
// request was accepted for asynchronous execution; it does not mean it ran.
type Result struct {
	Status  string // applied, accepted, queued, partial, failed, unverified
	Message string
	Done    []string
	Failed  []Failure
}

// Failure is one target that was not written. Error is raw: sanitize before display.
type Failure struct{ ID, Error string }

const (
	StatusApplied    = "applied"    // the write landed and was read back
	StatusAccepted   = "accepted"   // the API said OK; the effect is not observable
	StatusQueued     = "queued"     // asynchronous: the device or job has not necessarily run it
	StatusPartial    = "partial"    // some targets failed
	StatusFailed     = "failed"     // every target failed
	StatusUnverified = "unverified" // the API said OK but the read-back disagrees
)

// Action describes an operation and its review and execution steps. Class is
// the manifest class of the real CLI leaf (never supplied by a caller).
// Execute and Run reject plans this provider did not create and consume the
// plan before any write; a replayed plan is refused.
type Action struct {
	Name, Label, Class, Key string // Key is empty: bind no dedicated key
	Destructive             bool   // Class == destructive: plan Details carry a typed phrase (Plan.ReviewDetails)
	// TargetKinds is non-empty when an explicit Target is required: call
	// WithTarget before Preview.
	TargetKinds []string

	// Preview reads current state (GET only) and returns the plan to confirm.
	Preview func(context.Context) (*session.Plan, error)
	// Execute runs a previewed plan it drives itself (consumes the plan). Do not
	// pair it with component.Confirm, which executes the plan on confirmation.
	Execute func(context.Context, *session.Plan) (Result, error)
	// Run performs the writes for the session.Action handed to the
	// component.NewConfirm callback after the user confirmed.
	Run func(context.Context, session.Action) (Result, error)

	bind func(Target) Action
}

// WithTarget returns the action bound to an explicit target. For an action
// that takes none it returns the action unchanged.
func (a Action) WithTarget(t Target) Action {
	if a.bind == nil {
		return a
	}
	return a.bind(t)
}
