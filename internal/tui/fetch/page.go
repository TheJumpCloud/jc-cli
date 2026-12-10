package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
)

// Identity is the effective session identity, including endpoint overrides.
// Never include credentials in this value.
type Identity struct{ Profile, Org, Region, V1Host, V2Host, InsightsHost string }

// PageKey identifies one immutable query page or detail in a session cache.
type PageKey struct {
	Identity                                   Identity
	Kind, Resource, Query, Fields, Order, Page string
}

// PageResult describes only the data actually fetched; Total is nil when unknown.
type PageResult struct {
	Rows         []json.RawMessage
	Total        *int
	Continuation string
	Complete     bool
	FetchedAt    time.Time
	Generation   int64
}

type PageEntry struct {
	Result PageResult
	TTL    time.Duration
}

func copyRows(rows []json.RawMessage) []json.RawMessage {
	if rows == nil {
		return nil
	}
	out := make([]json.RawMessage, len(rows))
	for i := range rows {
		out[i] = append(json.RawMessage(nil), rows[i]...)
	}
	return out
}
func copyPage(p PageResult) PageResult {
	p.Rows = copyRows(p.Rows)
	if p.Total != nil {
		n := *p.Total
		p.Total = &n
	}
	return p
}

// CachedPage returns a copy, including stale entries. stale indicates that the
// caller should start a refresh; bypass ignores the cache for manual refresh.
func (f *Fetcher) CachedPage(key PageKey, bypass bool) (result PageResult, stale, ok bool) {
	if bypass {
		return PageResult{}, false, false
	}
	if f.identity != (Identity{}) {
		key.Identity = f.identity
	}
	f.Cache.mu.RLock()
	defer f.Cache.mu.RUnlock()
	entry, ok := f.Cache.pages[key]
	if !ok {
		return PageResult{}, false, false
	}
	return copyPage(entry.Result), time.Since(entry.Result.FetchedAt) > entry.TTL, true
}

// LoadPage returns a cancellable, bounded operation. Invoke run off the UI
// loop; it stores a result only if no invalidation occurred while it ran.
func (f *Fetcher) LoadPage(parent context.Context, key PageKey, generation int64, ttl, timeout time.Duration, load func(context.Context) (PageResult, error)) (run func() (PageResult, error), cancel context.CancelFunc) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if f.identity != (Identity{}) {
		key.Identity = f.identity
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	f.Cache.mu.Lock()
	epoch := f.Cache.epoch
	if f.Cache.latest == nil {
		f.Cache.latest = make(map[PageKey]int64)
	}
	if current, ok := f.Cache.latest[key]; !ok || generation > current {
		f.Cache.latest[key] = generation
	}
	f.Cache.mu.Unlock()
	return func() (PageResult, error) {
		defer cancel()
		result, err := load(ctx)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return PageResult{}, classifyError(err)
		}
		result.FetchedAt, result.Generation = time.Now(), generation
		f.Cache.mu.Lock()
		if f.Cache.epoch == epoch && f.Cache.latest[key] == generation {
			if old, ok := f.Cache.pages[key]; !ok || old.Result.Generation <= generation {
				f.Cache.pages[key] = PageEntry{Result: copyPage(result), TTL: ttl}
			}
		}
		f.Cache.mu.Unlock()
		return copyPage(result), nil
	}, cancel
}

// PageRequest returns a cached result immediately when available. On a stale
// hit it also returns a cancellable refresh; a miss or manual refresh returns
// only the operation. Run the operation away from the UI loop.
func (f *Fetcher) PageRequest(parent context.Context, key PageKey, generation int64, ttl, timeout time.Duration, refresh bool, load func(context.Context) (PageResult, error)) (cached *PageResult, run func() (PageResult, error), cancel context.CancelFunc) {
	if page, stale, ok := f.CachedPage(key, refresh); ok {
		page.Generation = generation
		cached = &page
		if !stale {
			return cached, nil, nil
		}
	}
	run, cancel = f.LoadPage(parent, key, generation, ttl, timeout, load)
	return cached, run, cancel
}

// ErrorKind lets screens distinguish cancellation from transient failures.
type ErrorKind string

const (
	ErrorTimeout   ErrorKind = "timeout"
	ErrorCancelled ErrorKind = "cancelled"
	ErrorRateLimit ErrorKind = "rate_limit"
	ErrorOther     ErrorKind = "other"
)

type FetchError struct {
	Kind       ErrorKind
	Err        error
	RetryAfter time.Duration
}

func (e *FetchError) Error() string { return e.Err.Error() }
func (e *FetchError) Unwrap() error { return e.Err }
func classifyError(err error) error {
	kind := ErrorOther
	var ae *api.APIError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		kind = ErrorTimeout
	case errors.Is(err, context.Canceled):
		kind = ErrorCancelled
	case errors.As(err, &ae) && ae.StatusCode == http.StatusTooManyRequests:
		kind = ErrorRateLimit
	}
	var response *api.PageHTTPError
	var retry time.Duration
	if kind == ErrorRateLimit && errors.As(err, &response) {
		retry = response.RetryAfter
	}
	return &FetchError{Kind: kind, Err: err, RetryAfter: retry}
}

// CollectBounded consumes a pull-based non-pageable source, never requesting
// another row after limit. At the bound completion and total remain unknown.
// next returns ok=false only when the source is exhausted.
func CollectBounded(ctx context.Context, limit int, next func(context.Context) (row json.RawMessage, ok bool, err error), progress func(int)) (PageResult, error) {
	if limit <= 0 {
		return PageResult{}, fmt.Errorf("limit must be positive")
	}
	var rows []json.RawMessage
	for len(rows) < limit {
		if err := ctx.Err(); err != nil {
			return PageResult{}, err
		}
		row, ok, err := next(ctx)
		if err != nil {
			return PageResult{}, err
		}
		if !ok {
			n := len(rows)
			return PageResult{Rows: rows, Total: &n, Complete: true}, nil
		}
		rows = append(rows, append(json.RawMessage(nil), row...))
		if progress != nil {
			progress(len(rows))
		}
	}
	return PageResult{Rows: rows}, nil
}

// CompleteResult adapts a non-pageable operation without inventing paging or
// progress. An over-limit result is rejected rather than falsely marked complete.
func CompleteResult(rows []json.RawMessage, limit int) (PageResult, error) {
	if limit <= 0 || len(rows) > limit {
		return PageResult{}, fmt.Errorf("complete result exceeds limit %d", limit)
	}
	n := len(rows)
	return PageResult{Rows: copyRows(rows), Total: &n, Complete: true}, nil
}
