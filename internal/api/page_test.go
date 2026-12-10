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

func TestPageV1AndSearch(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method == http.MethodPost {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["fields"] == nil {
				t.Errorf("search fields missing: %v %v", body, err)
			}
		}
		fmt.Fprint(w, `{"totalCount":10000,"results":[{"id":"1"}]}`)
	}))
	defer s.Close()
	c := NewV1ClientWithKey("x")
	c.BaseURL = s.URL
	p, err := c.ListPage(context.Background(), "/users", ListOptions{}, "")
	if err != nil || len(p.Rows) != 1 || p.Next != "1" || *p.Total != 10000 || calls != 1 {
		t.Fatalf("page=%+v calls=%d err=%v", p, calls, err)
	}
	_, err = c.SearchPage(context.Background(), "/search", map[string]any{"fields": []string{"id"}}, SearchOptions{}, "")
	if err != nil {
		t.Fatal(err)
	}
}
func TestPageV2LinksAndShape(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			fmt.Fprint(w, `{"other":[]}`)
		case "/evil":
			w.Header().Set("Link", `<https://example.org/evil>; rel="next"`)
			fmt.Fprint(w, `[{}]`)
		default:
			w.Header().Set("Link", `<?cursor=next>; rel="next"`)
			fmt.Fprint(w, `[{"id":1}]`)
		}
	}))
	defer s.Close()
	c := NewV2ClientWithKey("x")
	c.BaseURL = s.URL
	p, err := c.ListPage(context.Background(), "/items", V2ListOptions{}, "", false)
	if err != nil || p.Total != nil || p.Complete || p.Next == "" {
		t.Fatalf("%+v %v", p, err)
	}
	_, err = c.ListPage(context.Background(), "/items", V2ListOptions{}, p.Next, false)
	if err == nil {
		t.Fatal("repeated token accepted")
	}
	_, err = c.ListPage(context.Background(), "/bad", V2ListOptions{}, "", false)
	var shape *PageShapeError
	if !errors.As(err, &shape) {
		t.Fatalf("expected shape error: %v", err)
	}
	_, err = c.ListPage(context.Background(), "/evil", V2ListOptions{}, "", false)
	if err == nil {
		t.Fatal("cross origin accepted")
	}
}
