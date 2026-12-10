package api

import (
	"context"
	"errors"
)

// PageTraversal owns continuation and loop detection for one query. Fetch must
// request exactly the continuation it is given, without accumulating pages.
type PageTraversal struct {
	guard    PageGuard
	next     string
	complete bool
}

// Next fetches and validates one page. A traversal cannot be reused after completion.
func (t *PageTraversal) Next(ctx context.Context, fetch func(context.Context, string) (*Page, error)) (*Page, error) {
	if t.complete {
		return nil, &PageLoopError{Reason: "pagination traversal already complete"}
	}
	p, err := fetch(ctx, t.next)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, &PageShapeError{Err: errors.New("nil page")}
	}
	if err = t.guard.Check(p); err != nil {
		t.complete = true
		return nil, err
	}
	t.next = p.Next
	t.complete = p.Complete || p.Next == ""
	return p, nil
}
