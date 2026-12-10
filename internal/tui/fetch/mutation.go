package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/TheJumpCloud/jc-cli/internal/appupdate"
)

// MutationResultMsg is sent when a create/update/delete completes.
type MutationResultMsg struct {
	ResourceKey string
	Data        json.RawMessage // nil for delete
	Generation  int64
	Err         error
}

// mutationGuard must consume a single-use authorization immediately before a write.
func mutationGuard(guards []func() error) error {
	if len(guards) != 1 || guards[0] == nil {
		return fmt.Errorf("missing write authorization")
	}
	return guards[0]()
}

// DeleteV1 deletes a V1 resource and invalidates the cache.
func (f *Fetcher) DeleteV1(resourceKey, endpoint, id string, gen int64, guards ...func() error) tea.Cmd {
	return func() tea.Msg {
		if err := mutationGuard(guards); err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}
		client, err := f.NewV1Client()
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		_, err = client.Delete(ctx, fmt.Sprintf("%s/%s", endpoint, id))
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.InvalidateResource(resourceKey)

		return MutationResultMsg{ResourceKey: resourceKey, Generation: gen}
	}
}

// DeleteV2 deletes a V2 resource and invalidates the cache.
func (f *Fetcher) DeleteV2(resourceKey, endpoint, id string, gen int64, guards ...func() error) tea.Cmd {
	return func() tea.Msg {
		if err := mutationGuard(guards); err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}
		client, err := f.NewV2Client()
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		_, err = client.Delete(ctx, fmt.Sprintf("%s/%s", endpoint, id))
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.InvalidateResource(resourceKey)

		return MutationResultMsg{ResourceKey: resourceKey, Generation: gen}
	}
}

// CreateV1 creates a V1 resource and invalidates the cache.
func (f *Fetcher) CreateV1(resourceKey, endpoint string, body map[string]any, gen int64, guards ...func() error) tea.Cmd {
	return func() tea.Msg {
		if err := mutationGuard(guards); err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}
		client, err := f.NewV1Client()
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		data, err := client.Create(ctx, endpoint, body)
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.InvalidateResource(resourceKey)

		return MutationResultMsg{ResourceKey: resourceKey, Data: data, Generation: gen}
	}
}

// CreateV2 creates a V2 resource and invalidates the cache.
func (f *Fetcher) CreateV2(resourceKey, endpoint string, body map[string]any, gen int64, guards ...func() error) tea.Cmd {
	return func() tea.Msg {
		if err := mutationGuard(guards); err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}
		client, err := f.NewV2Client()
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		data, err := client.Create(ctx, endpoint, body)
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.InvalidateResource(resourceKey)

		return MutationResultMsg{ResourceKey: resourceKey, Data: data, Generation: gen}
	}
}

// UpdateV1 updates a V1 resource and invalidates the cache.
func (f *Fetcher) UpdateV1(resourceKey, endpoint, id string, body map[string]any, gen int64, guards ...func() error) tea.Cmd {
	return func() tea.Msg {
		if err := mutationGuard(guards); err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}
		client, err := f.NewV1Client()
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var data json.RawMessage
		if endpoint == "/applications" {
			// JumpCloud answers a partial application PUT with 200 and changes
			// nothing, so applications go through the read-merge-verify path.
			if _, ok := body["name"]; ok {
				return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: appupdate.ErrNameImmutable}
			}
			data, err = appupdate.Apply(ctx, client, id, body)
		} else {
			data, err = client.Update(ctx, fmt.Sprintf("%s/%s", endpoint, id), body)
		}
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.InvalidateResource(resourceKey)

		return MutationResultMsg{ResourceKey: resourceKey, Data: data, Generation: gen}
	}
}

// UpdateV2 updates a V2 resource and invalidates the cache.
func (f *Fetcher) UpdateV2(resourceKey, endpoint, id string, body map[string]any, gen int64, guards ...func() error) tea.Cmd {
	return func() tea.Msg {
		if err := mutationGuard(guards); err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}
		client, err := f.NewV2Client()
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		data, err := client.Update(ctx, fmt.Sprintf("%s/%s", endpoint, id), body)
		if err != nil {
			return MutationResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.InvalidateResource(resourceKey)

		return MutationResultMsg{ResourceKey: resourceKey, Data: data, Generation: gen}
	}
}
