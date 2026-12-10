package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
)

func TestPageRequestStaleRefreshAndManual(t *testing.T) {
	f := NewFetcher()
	key := PageKey{Resource: "users", Kind: "detail", Query: "same"}
	calls := 0
	load := func(context.Context) (PageResult, error) {
		calls++
		return PageResult{Rows: []json.RawMessage{json.RawMessage(fmt.Sprintf(`{"id":%d}`, calls))}}, nil
	}
	_, run, _ := f.PageRequest(context.Background(), key, 1, -time.Second, time.Second, false, load)
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	cached, run, _ := f.PageRequest(context.Background(), key, 2, time.Minute, time.Second, false, load)
	if cached == nil || string(cached.Rows[0]) != `{"id":1}` || run == nil {
		t.Fatal("stale detail not returned immediately")
	}
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	cached, run, _ = f.PageRequest(context.Background(), key, 3, time.Minute, time.Second, false, load)
	if cached == nil || string(cached.Rows[0]) != `{"id":2}` || run != nil {
		t.Fatal("fresh hit did not return immediately")
	}
	cached, run, _ = f.PageRequest(context.Background(), key, 4, time.Minute, time.Second, true, load)
	if cached != nil || run == nil {
		t.Fatal("manual refresh did not bypass cache")
	}
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
}
func TestPageNewerPendingLoadWins(t *testing.T) {
	f := NewFetcher()
	key := PageKey{Resource: "users"}
	old, _ := f.LoadPage(context.Background(), key, 1, time.Minute, time.Second, func(context.Context) (PageResult, error) {
		return PageResult{Rows: []json.RawMessage{json.RawMessage(`1`)}}, nil
	})
	newer, _ := f.LoadPage(context.Background(), key, 2, time.Minute, time.Second, func(context.Context) (PageResult, error) {
		return PageResult{Rows: []json.RawMessage{json.RawMessage(`2`)}}, nil
	})
	if _, err := old(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := f.CachedPage(key, false); ok {
		t.Fatal("old pending load cached")
	}
	if _, err := newer(); err != nil {
		t.Fatal(err)
	}
}
func TestCollectBoundedProgress(t *testing.T) {
	calls := 0
	var progress []int
	result, err := CollectBounded(context.Background(), 3, func(context.Context) (json.RawMessage, bool, error) { calls++; return json.RawMessage(`{}`), true, nil }, func(n int) { progress = append(progress, n) })
	if err != nil || calls != 3 || result.Complete || result.Total != nil || len(progress) != 3 || progress[2] != 3 {
		t.Fatalf("result=%+v calls=%d progress=%v err=%v", result, calls, progress, err)
	}
	result, err = CollectBounded(context.Background(), 3, func(context.Context) (json.RawMessage, bool, error) { return nil, false, nil }, nil)
	if err != nil || !result.Complete || result.Total == nil || *result.Total != 0 {
		t.Fatal("exhaustion not reported")
	}
}
func TestLegacyCacheTenantIdentity(t *testing.T) {
	shared := NewCache()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprintf(w, `{"results":[{"id":"same","tenant":%d}],"totalCount":1}`, calls)
	}))
	defer srv.Close()
	a := NewFetcherFor(Identity{Profile: "a", Org: "one"})
	b := NewFetcherFor(Identity{Profile: "b", Org: "two"})
	a.Cache = shared
	b.Cache = shared
	a.NewV1Client = func() (*api.V1Client, error) { return newTestV1Client(srv.URL) }
	b.NewV1Client = a.NewV1Client
	x := a.FetchV1List("users", "/systemusers", api.ListOptions{}, 1)().(ListResultMsg)
	y := b.FetchV1List("users", "/systemusers", api.ListOptions{}, 2)().(ListResultMsg)
	if x.Err != nil || y.Err != nil || calls != 2 || string(x.Data[0]) == string(y.Data[0]) {
		t.Fatalf("cross-tenant cache hit: %v %v calls=%d", x.Err, y.Err, calls)
	}
}
