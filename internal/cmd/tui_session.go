package cmd

import (
	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/config"
	tuifetch "github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"sync/atomic"
)

var tuiSessionEpoch atomic.Uint64

func newTUISession() *session.Session {
	profile := config.ActiveProfile()
	return session.New(session.Options{Profile: profile, OrgID: config.OrgID(), Role: config.ProfileRole(profile), Hosts: api.CurrentHosts(), Fetcher: tuifetch.NewFetcher(), Epoch: tuiSessionEpoch.Add(1), Lookup: func(path string) (string, bool) { c, ok := commandClass[path]; return c, ok }})
}
