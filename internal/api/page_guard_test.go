package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPageGuard(t *testing.T) {
	row := func(s string) []json.RawMessage { return []json.RawMessage{json.RawMessage(s)} }
	var guard PageGuard
	for _, p := range []*Page{{Rows: row(`{"id":"1"}`), Next: "a"}, {Rows: row(`{"id":"2"}`), Next: "b"}} {
		if err := guard.Check(p); err != nil {
			t.Fatal(err)
		}
	}
	var loop *PageLoopError
	if err := guard.Check(&Page{Rows: row(`{"id":"3"}`), Next: "a"}); !errors.As(err, &loop) {
		t.Fatalf("cycle: %v", err)
	}
	var contents PageGuard
	if err := contents.Check(&Page{Rows: row(`{"id":"1","name":"old"}`), Next: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := contents.Check(&Page{Rows: row(`{"id":"1","name":"new"}`), Next: "b"}); !errors.As(err, &loop) {
		t.Fatalf("duplicate: %v", err)
	}
}

func TestPageRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		header string
		want   time.Duration
	}{{"12", 12 * time.Second}, {"", 0}, {"invalid", 0}} {
		t.Run(tc.header, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.header != "" {
					w.Header().Set("Retry-After", tc.header)
				}
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			defer s.Close()
			c := NewV1ClientWithKey("x")
			c.BaseURL = s.URL
			c.HTTP = s.Client()
			_, err := c.ListPage(context.Background(), "/users", ListOptions{}, "")
			var pe *PageHTTPError
			var ae *APIError
			if !errors.As(err, &pe) || !errors.As(err, &ae) || ae.StatusCode != 429 || pe.RetryAfter != tc.want {
				t.Fatalf("error=%v page=%+v", err, pe)
			}
		})
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := retryAfter(now.Add(20*time.Second).Format(http.TimeFormat), now); got != 20*time.Second {
		t.Fatal(got)
	}
}
