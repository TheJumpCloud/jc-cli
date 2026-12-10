package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
)

func TestPageRateLimitRetryAfter(t *testing.T) {
	for _, header := range []string{"12", ""} {
		t.Run(header, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if header != "" {
					w.Header().Set("Retry-After", header)
				}
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			defer srv.Close()
			client := api.NewV1ClientWithKey("x")
			client.BaseURL = srv.URL
			client.HTTP = srv.Client()
			f := NewFetcher()
			run, _ := f.LoadPage(context.Background(), PageKey{}, 1, time.Minute, time.Second, func(ctx context.Context) (PageResult, error) {
				_, err := client.ListPage(ctx, "/users", api.ListOptions{}, "")
				return PageResult{}, err
			})
			_, err := run()
			var fe *FetchError
			want := time.Duration(0)
			if header != "" {
				want = 12 * time.Second
			}
			if !errors.As(err, &fe) || fe.Kind != ErrorRateLimit || fe.RetryAfter != want {
				t.Fatalf("got %#v", err)
			}
		})
	}
}
