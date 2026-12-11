package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/TheJumpCloud/jc-cli/internal/api"
)

// API selects the JumpCloud API family of a request.
type API string

const (
	V1 API = "v1"
	V2 API = "v2"
)

// Call names the api client method a request goes through. It matters: Post
// sends no body for nil while Create sends "null", Update is a PUT.
type Call string

const (
	Get    Call = "Get"
	Post   Call = "Post"
	Create Call = "Create"
	Update Call = "Update"
	Delete Call = "Delete"
)

// Request is one JumpCloud write (or read) as the CLI and the TUI both build
// it. Sharing the builders that return it is what keeps the two surfaces from
// drifting; contract tests record the HTTP they produce.
type Request struct {
	API  API
	Call Call
	Path string
	Body any
}

// Method is the HTTP method the call sends.
func (r Request) Method() string {
	switch r.Call {
	case Get:
		return http.MethodGet
	case Update:
		return http.MethodPut
	case Delete:
		return http.MethodDelete
	}
	return http.MethodPost
}

// DoV1 sends r through a V1 client.
func (r Request) DoV1(ctx context.Context, c *api.V1Client) (json.RawMessage, error) {
	switch r.Call {
	case Get:
		return c.Get(ctx, r.Path)
	case Post:
		return c.Post(ctx, r.Path, r.Body)
	case Create:
		return c.Create(ctx, r.Path, r.Body)
	case Update:
		return c.Update(ctx, r.Path, r.Body)
	case Delete:
		return c.Delete(ctx, r.Path)
	}
	return nil, fmt.Errorf("unsupported v1 call %q", r.Call)
}

// DoV2 sends r through a V2 client.
func (r Request) DoV2(ctx context.Context, c *api.V2Client) (json.RawMessage, error) {
	switch r.Call {
	case Get:
		return c.Get(ctx, r.Path)
	case Create, Post:
		return c.Create(ctx, r.Path, r.Body)
	case Update:
		return c.Update(ctx, r.Path, r.Body)
	case Delete:
		return c.Delete(ctx, r.Path)
	}
	return nil, fmt.Errorf("unsupported v2 call %q", r.Call)
}

// Clients supplies API clients pinned to one session (identity and hosts).
type Clients struct {
	V1 func() (*api.V1Client, error)
	V2 func() (*api.V2Client, error)
}

// Do sends r through the client of its API family.
func (c Clients) Do(ctx context.Context, r Request) (json.RawMessage, error) {
	switch r.API {
	case V1:
		if c.V1 == nil {
			return nil, fmt.Errorf("no v1 client")
		}
		cl, err := c.V1()
		if err != nil {
			return nil, err
		}
		return r.DoV1(ctx, cl)
	case V2:
		if c.V2 == nil {
			return nil, fmt.Errorf("no v2 client")
		}
		cl, err := c.V2()
		if err != nil {
			return nil, err
		}
		return r.DoV2(ctx, cl)
	}
	return nil, fmt.Errorf("unknown api %q", r.API)
}

// Read performs a GET. Build functions use it for the reads a preview needs.
func (c Clients) Read(ctx context.Context, a API, path string) (json.RawMessage, error) {
	return c.Do(ctx, Request{API: a, Call: Get, Path: path})
}

// Reader is the read-only view of Clients handed to Op.Build.
type Reader interface {
	Read(ctx context.Context, a API, path string) (json.RawMessage, error)
}
