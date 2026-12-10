package tui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

func TestHeaderOrgLookupDoesNotBlockKeyboard(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = w.Write([]byte(`{"results":[{"_id":"id","displayName":"Verified"}]}`))
	}))
	defer server.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	f := fetch.NewFetcher()
	f.NewV1Client = func() (*api.V1Client, error) {
		c := api.NewV1ClientWithKey("test")
		c.BaseURL = server.URL
		return c, nil
	}
	app := NewApp(&mockScreen{title: "Home"}, session.New(session.Options{Profile: "p", OrgID: "id", Fetcher: f}))
	cmd := app.Init()
	if cmd == nil {
		t.Fatal("lookup not scheduled")
	}
	done := make(chan tea.Msg, 1)
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, child := range batch {
				go func(c tea.Cmd) { done <- c() }(child)
			}
		} else {
			done <- msg
		}
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("lookup not started")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if !app.quitting {
		t.Fatal("keyboard blocked")
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("lookup did not finish")
	}
}
