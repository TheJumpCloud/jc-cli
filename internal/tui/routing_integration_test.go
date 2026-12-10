package tui_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
	tea "github.com/charmbracelet/bubbletea"
)

func TestRoutingListHelpDelayedResult(t *testing.T) {
	calls := 0
	entry := tui.ResourceEntry{Key: "fake", DisplayName: "Fake", Schema: schema.ResourceSchema{DefaultFields: []string{"name"}}, ListFunc: func(context.Context, *api.V2Client) ([]json.RawMessage, int, error) {
		calls++
		return []json.RawMessage{json.RawMessage(`{"id":"1","name":"Alice"}`)}, 1, nil
	}}
	list := screen.NewListScreen(entry)
	f := fetch.NewFetcher()
	f.NewV2Client = func() (*api.V2Client, error) { return &api.V2Client{}, nil }
	list.SetFetcher(f)
	app := tui.NewApp(list)
	init := app.Init()
	batch := init().(tea.BatchMsg)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	_, _ = app.Update(tui.PushScreenMsg{Screen: screen.NewHelpScreen()})
	// Run the fetch child, keeping its result until the overlay is mounted.
	msg := batch[1]()
	_, cmd := app.Update(msg)
	if cmd != nil { // only engine follow-ups can be emitted by this fetch
		if _, ok := cmd().(tea.BatchMsg); !ok {
			t.Fatal("unexpected fetch follow-up")
		}
	}
	_, _ = app.Update(tui.PopScreenMsg{})
	if !strings.Contains(app.View(), "Alice") || calls != 1 {
		t.Fatalf("list not populated, calls=%d view=%s", calls, app.View())
	}
}
