package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestPageCacheIdentityStaleAndCopy(t *testing.T) {
	f := NewFetcher()
	a := PageKey{Identity: Identity{Profile: "a", Org: "one"}, Resource: "users", Kind: "detail", Query: "same"}
	b := a
	b.Identity.Org = "two"
	run, _ := f.LoadPage(context.Background(), a, 1, -time.Second, time.Second, func(context.Context) (PageResult, error) {
		return PageResult{Rows: []json.RawMessage{json.RawMessage(`{"id":"same"}`)}}, nil
	})
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := f.CachedPage(b, false); ok {
		t.Fatal("cross-tenant cache hit")
	}
	p, stale, ok := f.CachedPage(a, false)
	if !ok || !stale {
		t.Fatal("expected stale detail")
	}
	p.Rows[0][0] = 'x'
	p, _, _ = f.CachedPage(a, false)
	if p.Rows[0][0] != '{' {
		t.Fatal("cache was mutated")
	}
	run, _ = f.LoadPage(context.Background(), a, 2, time.Minute, time.Second, func(context.Context) (PageResult, error) {
		return PageResult{Rows: []json.RawMessage{json.RawMessage(`{"id":"updated"}`)}}, nil
	})
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	p, stale, ok = f.CachedPage(a, false)
	if !ok || stale || string(p.Rows[0]) != `{"id":"updated"}` {
		t.Fatal("refresh failed")
	}
}
func TestPageCancelAndInvalidate(t *testing.T) {
	f := NewFetcher()
	key := PageKey{Resource: "users"}
	started := make(chan struct{})
	done := make(chan error, 1)
	run, cancel := f.LoadPage(context.Background(), key, 1, time.Minute, time.Minute, func(ctx context.Context) (PageResult, error) {
		close(started)
		<-ctx.Done()
		return PageResult{}, ctx.Err()
	})
	go func() { _, err := run(); done <- err }()
	<-started
	cancel()
	var fe *FetchError
	if err := <-done; !errors.As(err, &fe) || fe.Kind != ErrorCancelled {
		t.Fatalf("cancel: %v", err)
	}
	run, _ = f.LoadPage(context.Background(), key, 2, time.Minute, time.Second, func(context.Context) (PageResult, error) { return PageResult{Complete: true}, nil })
	f.Cache.InvalidateResource("users")
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := f.CachedPage(key, false); ok {
		t.Fatal("invalidated load refilled cache")
	}
}
