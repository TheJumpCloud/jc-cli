package fetch

import (
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestMutationsRequireGuard(t *testing.T) {
	f := &Fetcher{}
	cases := []struct {
		name string
		cmd  func(...func() error) tea.Cmd
	}{
		{"delete v1", func(g ...func() error) tea.Cmd { return f.DeleteV1("users", "/users", "id", 1, g...) }},
		{"delete v2", func(g ...func() error) tea.Cmd { return f.DeleteV2("users", "/users", "id", 1, g...) }},
		{"create v1", func(g ...func() error) tea.Cmd { return f.CreateV1("users", "/users", nil, 1, g...) }},
		{"create v2", func(g ...func() error) tea.Cmd { return f.CreateV2("users", "/users", nil, 1, g...) }},
		{"update v1", func(g ...func() error) tea.Cmd { return f.UpdateV1("users", "/users", "id", nil, 1, g...) }},
		{"update v2", func(g ...func() error) tea.Cmd { return f.UpdateV2("users", "/users", "id", nil, 1, g...) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, guards := range [][]func() error{nil, {func() error { return errors.New("denied") }}} {
				if res := tc.cmd(guards...)().(MutationResultMsg); res.Err == nil {
					t.Fatal("unauthorized write allowed")
				}
			}
		})
	}
}
