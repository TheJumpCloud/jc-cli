package cmd

import (
	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/config"
	tuifetch "github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"sync/atomic"
)

var tuiSessionEpoch atomic.Uint64

// lastTUISession is the session most recently built by newTUISession. It lets
// newTUIRecipeDispatcher() default to it until cmd/tui.go passes the session
// explicitly (that file is outside this task's ownership).
var lastTUISession atomic.Pointer[session.Session]

func tuiCommandClass(path string) (string, bool) { c, ok := commandClass[path]; return c, ok }

func newTUISession() *session.Session {
	profile := config.ActiveProfile()
	hosts := api.CurrentHosts()
	// Key the session cache by effective identity so tenants never share entries.
	fetcher := tuifetch.NewFetcherFor(tuifetch.Identity{Profile: profile, Org: config.OrgID(), Region: hosts.Region, V1Host: hosts.V1, V2Host: hosts.V2, InsightsHost: hosts.Insights})
	s := session.New(session.Options{Profile: profile, OrgID: config.OrgID(), Role: config.ProfileRole(profile), Hosts: hosts, Fetcher: fetcher, Epoch: tuiSessionEpoch.Add(1), Lookup: tuiCommandClass})
	lastTUISession.Store(s)
	return s
}
