package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Page is one response, not an accumulated result. Total is nil when unknown.
type Page struct {
	Rows     []json.RawMessage
	Total    *int
	Next     string
	Complete bool
}

// PageShapeError means the server response did not contain the expected array.
type PageShapeError struct{ Err error }

func (e *PageShapeError) Error() string { return "invalid page response: " + e.Err.Error() }
func (e *PageShapeError) Unwrap() error { return e.Err }

func pageArray(raw json.RawMessage) ([]json.RawMessage, error) {
	// JumpCloud answers an empty collection with a literal null as often as with [].
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	if !isJSONArray(raw) {
		return nil, &PageShapeError{fmt.Errorf("expected array")}
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, &PageShapeError{err}
	}
	return rows, nil
}

// PageHTTPError preserves the API error and the server's retry delay, if supplied.
type PageHTTPError struct {
	Err        error
	RetryAfter time.Duration
}

func (e *PageHTTPError) Error() string { return e.Err.Error() }
func (e *PageHTTPError) Unwrap() error { return e.Err }

func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		if seconds > int64((time.Duration(1<<63-1))/time.Second) {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil && date.After(now) {
		return date.Sub(now)
	}
	return 0
}

func responseError(resp *http.Response, endpoint string, body []byte) error {
	return &PageHTTPError{Err: NewAPIError(resp.StatusCode, endpoint, body), RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
}

func pageResponse(c *Client, req *http.Request, endpoint string) ([]byte, http.Header, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, responseError(resp, endpoint, body)
	}
	return body, resp.Header, nil
}

func v1Page(body []byte, skip int) (*Page, error) {
	if isJSONArray(body) {
		rows, err := pageArray(body)
		if err != nil {
			return nil, err
		}
		n := len(rows)
		return &Page{Rows: rows, Total: &n, Complete: true}, nil
	}
	var wrapper struct {
		Results json.RawMessage `json:"results"`
		Total   *int            `json:"totalCount"`
	}
	if err := json.Unmarshal(body, &wrapper); err != nil {
		return nil, &PageShapeError{err}
	}
	rows, err := pageArray(wrapper.Results)
	if err != nil {
		return nil, err
	}
	if wrapper.Total == nil || *wrapper.Total < 0 {
		return nil, &PageShapeError{fmt.Errorf("missing or invalid totalCount")}
	}
	p := &Page{Rows: rows, Total: wrapper.Total}
	next := skip + len(rows)
	p.Complete = len(rows) == 0 || next >= *p.Total
	if !p.Complete {
		p.Next = strconv.Itoa(next)
	}
	return p, nil
}

// ListPage requests a single V1 page. continuation is empty or a prior Next.
func (c *V1Client) ListPage(ctx context.Context, endpoint string, opts ListOptions, continuation string) (*Page, error) {
	skip, err := pageSkip(continuation)
	if err != nil {
		return nil, err
	}
	u, err := c.buildListURL(endpoint, skip, opts.effectivePageSize(), opts)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	body, _, err := pageResponse(c.Client, req, endpoint)
	if err != nil {
		return nil, err
	}
	return v1Page(body, skip)
}

// SearchPage requests one V1 POST search page, retaining all search body fields.
func (c *V1Client) SearchPage(ctx context.Context, endpoint string, searchBody any, opts SearchOptions, continuation string) (*Page, error) {
	skip, err := pageSkip(continuation)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(searchBody)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("search body must be an object")
	}
	size := DefaultPageSize
	if opts.Limit > 0 && opts.Limit < size {
		size = opts.Limit
	}
	m["skip"] = skip
	m["limit"] = size
	if opts.Sort != "" {
		m["sort"] = opts.Sort
	}
	raw, err = json.Marshal(m)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	body, _, err := pageResponse(c.Client, req, endpoint)
	if err != nil {
		return nil, err
	}
	return v1Page(body, skip)
}
func pageSkip(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid page continuation %q", s)
	}
	return n, nil
}

// ListPage requests one V2 page. skipPaging must only be enabled for an
// endpoint whose skip contract is verified; opaque cursor endpoints need their own helper.
// Callers must detect repeated pages and continuation tokens across requests.
func (c *V2Client) ListPage(ctx context.Context, endpoint string, opts V2ListOptions, continuation string, skipPaging bool) (*Page, error) {
	initial, err := c.buildV2ListURL(endpoint, opts)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(initial)
	if err != nil {
		return nil, err
	}
	requestURL := initial
	if continuation != "" {
		u, e := url.Parse(continuation)
		if e != nil {
			return nil, e
		}
		u = base.ResolveReference(u)
		if !isSameOrigin(u.String(), initial) || u.Path != base.Path || u.User != nil || u.Fragment != "" {
			return nil, fmt.Errorf("invalid pagination origin or path")
		}
		requestURL = u.String()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	body, headers, err := pageResponse(c.Client, req, endpoint)
	if err != nil {
		return nil, err
	}
	raw := json.RawMessage(body)
	if !isJSONArray(raw) {
		var obj map[string]json.RawMessage
		if err = json.Unmarshal(body, &obj); err != nil {
			return nil, &PageShapeError{err}
		}
		raw = obj[opts.ResponseKey]
		if len(raw) == 0 {
			raw = obj["results"]
		}
	}
	rows, err := pageArray(raw)
	if err != nil {
		return nil, err
	}
	next := parseLinkNext(headers.Get("Link"))
	if next != "" {
		u, e := url.Parse(next)
		if e != nil {
			return nil, e
		}
		u = base.ResolveReference(u)
		if !isSameOrigin(u.String(), initial) || u.Path != base.Path || u.User != nil || u.Fragment != "" {
			return nil, fmt.Errorf("invalid pagination origin or path")
		}
		next = u.String()
	} else if skipPaging && len(rows) >= pageSizeForV2List(opts) {
		next, err = addSkipToURL(requestURL, len(rows))
		if err != nil {
			return nil, err
		}
	}
	if len(rows) == 0 {
		next = ""
	}
	if next == requestURL {
		return nil, &PageLoopError{Reason: "repeated pagination continuation"}
	}
	return &Page{Rows: rows, Next: next, Complete: next == ""}, nil
}
