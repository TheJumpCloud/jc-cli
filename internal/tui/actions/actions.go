// Package actions defines the screen-independent interface for supported writes.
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

// Action describes an operation and its review and execution steps. Execute
// must reject plans it did not create and consume the plan before any write.
type Action struct {
	Name, Label, Class, Key string
	Preview                 func(context.Context) (*session.Plan, error)
	Execute                 func(context.Context, *session.Plan) error
}
