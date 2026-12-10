package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPageV1TenThousandFirstHundred(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("skip") != "0" || r.URL.Query().Get("limit") != "100" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		rows := make([]map[string]string, 100)
		for i := range rows {
			rows[i] = map[string]string{"id": fmt.Sprint(i)}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": rows, "totalCount": 10000})
	}))
	defer srv.Close()
	c := NewV1ClientWithKey("x")
	c.BaseURL = srv.URL
	p, err := c.ListPage(context.Background(), "/users", ListOptions{}, "")
	if err != nil || calls != 1 || len(p.Rows) != 100 || p.Total == nil || *p.Total != 10000 || p.Complete {
		t.Fatalf("page=%+v calls=%d err=%v", p, calls, err)
	}
}
func TestPageTraversalGuards(t *testing.T) {
	cases := [][]Page{
		{{Rows: []json.RawMessage{json.RawMessage(`{"id":"1"}`)}, Next: "a"}, {Rows: []json.RawMessage{json.RawMessage(`{"id":"2"}`)}, Next: "b"}, {Rows: []json.RawMessage{json.RawMessage(`{"id":"3"}`)}, Next: "a"}},
		{{Rows: []json.RawMessage{json.RawMessage(`{"id":"1"}`)}, Next: "a"}, {Rows: []json.RawMessage{json.RawMessage(`{"id":"1"}`)}, Next: "b"}},
	}
	for _, pages := range cases {
		tr := PageTraversal{}
		i := 0
		get := func(context.Context, string) (*Page, error) { p := pages[i]; i++; return &p, nil }
		for j := range pages {
			_, err := tr.Next(context.Background(), get)
			if j == len(pages)-1 {
				var loop *PageLoopError
				if !errors.As(err, &loop) {
					t.Fatalf("expected loop error: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		}
	}
}
