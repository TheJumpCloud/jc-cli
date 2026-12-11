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

// A literal null results array is an empty collection, not a shape error; a
// missing or non-array one still is.
func TestPageNullResultsIsEmpty(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1null":
			fmt.Fprint(w, `{"totalCount":0,"results":null}`)
		case "/v2null":
			fmt.Fprint(w, `{"results": null}`)
		case "/v2keynull":
			fmt.Fprint(w, `{"rules":null}`)
		case "/missing":
			fmt.Fprint(w, `{"totalCount":0}`)
		case "/string":
			fmt.Fprint(w, `{"totalCount":0,"results":"x"}`)
		}
	}))
	defer s.Close()
	v1 := NewV1ClientWithKey("x")
	v1.BaseURL = s.URL
	p, err := v1.ListPage(context.Background(), "/v1null", ListOptions{}, "")
	if err != nil || len(p.Rows) != 0 || !p.Complete || p.Total == nil || *p.Total != 0 {
		t.Fatalf("v1 null: %+v %v", p, err)
	}
	v2 := NewV2ClientWithKey("x")
	v2.BaseURL = s.URL
	for _, c := range []struct {
		path string
		opts V2ListOptions
	}{{"/v2null", V2ListOptions{}}, {"/v2keynull", V2ListOptions{ResponseKey: "rules"}}} {
		p, err := v2.ListPage(context.Background(), c.path, c.opts, "", false)
		if err != nil || len(p.Rows) != 0 || !p.Complete {
			t.Fatalf("v2 %s: %+v %v", c.path, p, err)
		}
	}
	for _, path := range []string{"/missing", "/string"} {
		var shape *PageShapeError
		if _, err := v1.ListPage(context.Background(), path, ListOptions{}, ""); !errors.As(err, &shape) {
			t.Fatalf("%s accepted: %v", path, err)
		}
	}
}
