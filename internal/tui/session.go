package tui

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// AttachSession supplies session services to consumers before they are initialized.
func AttachSession(screen Screen, s *session.Session) {
	if consumer, ok := screen.(session.Consumer); ok {
		consumer.SetSession(s)
	}
}

type orgNameMsg struct{ name string }

func lookupOrgName(s *session.Session) tea.Cmd {
	if s == nil || s.Fetcher() == nil || s.Fetcher().NewV1Client == nil {
		return nil
	}
	return func() tea.Msg {
		client, err := s.Fetcher().NewV1Client()
		if err != nil {
			return orgNameMsg{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		data, err := client.Get(ctx, "/organizations")
		if err != nil {
			return orgNameMsg{}
		}
		return orgNameMsg{name: verifiedOrgName(data, s.OrgID())}
	}
}

func verifiedOrgName(data []byte, id string) string {
	var wrapper struct {
		Results []api.Organization `json:"results"`
	}
	if json.Unmarshal(data, &wrapper) != nil {
		return ""
	}
	orgs := wrapper.Results
	if orgs == nil {
		var org api.Organization
		if json.Unmarshal(data, &org) != nil || org.ID == "" {
			return ""
		}
		orgs = []api.Organization{org}
	}
	if id != "" {
		name, matches := "", 0
		for _, org := range orgs {
			if org.ID == id {
				name = strings.TrimSpace(org.DisplayName)
				matches++
			}
		}
		if matches == 1 {
			return name
		}
		return ""
	}
	if len(orgs) == 1 && orgs[0].ID != "" {
		return strings.TrimSpace(orgs[0].DisplayName)
	}
	return ""
}
