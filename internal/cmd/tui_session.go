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
	hosts := api.CurrentHosts()
	// Key the session cache by effective identity so tenants never share entries.
	fetcher := tuifetch.NewFetcherFor(tuifetch.Identity{Profile: profile, Org: config.OrgID(), Region: hosts.Region, V1Host: hosts.V1, V2Host: hosts.V2, InsightsHost: hosts.Insights})
	return session.New(session.Options{Profile: profile, OrgID: config.OrgID(), Role: config.ProfileRole(profile), Hosts: hosts, Fetcher: fetcher, Epoch: tuiSessionEpoch.Add(1), Lookup: func(path string) (string, bool) { c, ok := commandClass[path]; return c, ok }})
}
