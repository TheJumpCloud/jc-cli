package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/graph"
	"github.com/TheJumpCloud/jc-cli/internal/tui/actions"
	tuifetch "github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// installTUIActions registers the supported operations on s. Only operations
// whose CLI leaf exists with the declared class are registered, and clients are
// pinned to the session.
func installTUIActions(s *session.Session) {
	s.WithActions(newTUIActions(s, pinnedActionClients(s), NewRootCmd()))
}

func newTUIActions(s *session.Session, c actions.Clients, root *cobra.Command) *actions.Registry {
	return actions.New(s, c, registeredTUIOps(root))
}

// registeredTUIOps keeps the ops whose Path is a real leaf of root, annotated
// with the class commandClass declares. Anything else is dropped (fail closed).
func registeredTUIOps(root *cobra.Command) []actions.Op {
	var out []actions.Op
	for _, op := range tuiActionOps() {
		path := ""
		for i, p := range op.Path {
			if i > 0 {
				path += " "
			}
			path += p
		}
		leaf, _, err := root.Find(op.Path[1:])
		want, ok := commandClass[path]
		if err != nil || leaf == nil || leaf.CommandPath() != path || leaf.HasSubCommands() || !ok || leaf.Annotations[AnnotationClass] != want {
			continue
		}
		out = append(out, op)
	}
	return out
}

// pinnedActionClients builds clients from the session's fetcher (whose identity
// keys its cache) and the session's hosts, and refuses to run once the live
// profile, org or hosts no longer match the session.
func pinnedActionClients(s *session.Session) actions.Clients {
	guard := func() error {
		f := s.Fetcher()
		if f == nil {
			return errors.New("session has no fetcher")
		}
		if live := liveTUIIdentity(); live != f.Identity() || config.ActiveProfile() != s.Profile() {
			return errors.New("the active profile, org or region changed since this session started; reopen the TUI")
		}
		return nil
	}
	return actions.Clients{
		V1: func() (*api.V1Client, error) {
			if err := guard(); err != nil {
				return nil, err
			}
			c, err := s.Fetcher().NewV1Client()
			if err == nil && s.Hosts().V1 != "" {
				c.BaseURL = s.Hosts().V1
			}
			return c, err
		},
		V2: func() (*api.V2Client, error) {
			if err := guard(); err != nil {
				return nil, err
			}
			c, err := s.Fetcher().NewV2Client()
			if err == nil && s.Hosts().V2 != "" {
				c.BaseURL = s.Hosts().V2
			}
			return c, err
		},
	}
}

func liveTUIIdentity() tuifetch.Identity {
	h := api.CurrentHosts()
	return tuifetch.Identity{Profile: config.ActiveProfile(), Org: config.OrgID(), Region: h.Region, V1Host: h.V1, V2Host: h.V2, InsightsHost: h.Insights}
}

// --- operations ---

// subject describes how to read and name one kind of resource for a preview.
type subject struct {
	api    actions.API
	prefix string
	fields []string // name candidates, first non-empty wins
	noun   string
}

var tuiSubjects = map[string]subject{
	"users":         {actions.V1, "/systemusers/", []string{"username"}, "user"},
	"devices":       {actions.V1, "/systems/", []string{"hostname", "displayName"}, "device"},
	"user-groups":   {actions.V2, "/usergroups/", []string{"name"}, "user group"},
	"device-groups": {actions.V2, "/systemgroups/", []string{"name"}, "device group"},
	"apps":          {actions.V1, "/applications/", []string{"displayLabel", "name"}, "application"},
	"commands":      {actions.V1, "/commands/", []string{"name"}, "command"},
}

// read fetches one object and returns it with its display name.
func (sub subject) read(ctx context.Context, rd actions.Reader, id string) (map[string]any, string, error) {
	raw, err := rd.Read(ctx, sub.api, sub.prefix+id)
	if err != nil {
		return nil, "", fmt.Errorf("reading %s %s: %w", sub.noun, id, err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, "", fmt.Errorf("parsing %s %s: %w", sub.noun, id, err)
	}
	for _, f := range sub.fields {
		if v, _ := obj[f].(string); v != "" {
			return obj, v, nil
		}
	}
	return obj, "", nil
}

// perID plans one request per selected ID, reading each object first (as the
// CLI does) for its name and prior state.
func perID(step func(id string) actions.Request, after any, before func(map[string]any) any, verify func(id string, obj map[string]any) error) func(context.Context, actions.Reader, actions.Params) (actions.Built, error) {
	return func(ctx context.Context, rd actions.Reader, p actions.Params) (actions.Built, error) {
		sub := tuiSubjects[p.Resource]
		var b actions.Built
		b.After = after
		for _, id := range p.IDs {
			obj, name, err := sub.read(ctx, rd, id)
			if err != nil {
				return b, err
			}
			if len(p.IDs) == 1 {
				b.Name = name
				if before != nil {
					b.Before = before(obj)
				}
			}
			b.Steps = append(b.Steps, actions.Step{ID: id, Req: step(id)})
		}
		if verify != nil {
			b.Verify = func(ctx context.Context, rd actions.Reader) error {
				for _, id := range p.IDs {
					obj, _, err := sub.read(ctx, rd, id)
					if err != nil {
						return err
					}
					if err := verify(id, obj); err != nil {
						return err
					}
				}
				return nil
			}
		}
		return b, nil
	}
}

func lockOp(name, label string, lock bool) actions.Op {
	verify := func(id string, obj map[string]any) error {
		got, ok := obj["account_locked"].(bool)
		if !ok {
			return fmt.Errorf("user %s does not report account_locked", id)
		}
		if got != lock {
			return fmt.Errorf("user %s still has account_locked=%v", id, got)
		}
		return nil
	}
	return actions.Op{
		Name: name, Label: label, Path: []string{"jc", "users", name}, Resources: []string{"users"}, Multi: true,
		Done: actions.StatusApplied,
		Build: perID(func(id string) actions.Request { return userLockRequest(id, lock) },
			map[string]any{"account_locked": lock},
			func(o map[string]any) any { return map[string]any{"account_locked": o["account_locked"]} },
			verify),
	}
}

func tuiActionOps() []actions.Op {
	userRes, devRes := []string{"users"}, []string{"devices"}
	ops := []actions.Op{
		lockOp("lock", "Lock account", true),
		lockOp("unlock", "Unlock account", false),
		{Name: "reset-mfa", Label: "Reset MFA", Path: []string{"jc", "users", "reset-mfa"}, Resources: userRes, Multi: true, Done: actions.StatusAccepted,
			Build: perID(func(id string) actions.Request { return userActionRequest(id, "resetmfa") }, map[string]any{"action": "reset-mfa"}, nil, nil)},
		// reset-password sends no password (POST /expire expires it); declare the path
		// sensitive anyway so a future body can never be rendered.
		{Name: "reset-password", Label: "Reset password", Path: []string{"jc", "users", "reset-password"}, Resources: userRes, Multi: true, Done: actions.StatusAccepted, Sensitive: []string{"password"},
			Build: perID(func(id string) actions.Request { return userActionRequest(id, "expire") }, map[string]any{"action": "expire password"}, nil, nil)},
		{Name: "delete", Label: "Delete user", Path: []string{"jc", "users", "delete"}, Resources: userRes, Multi: true, Done: actions.StatusAccepted,
			Build: perID(userDeleteRequest, map[string]any{"action": "delete"}, nil, nil)},
	}
	for _, m := range []struct{ verb, label string }{{"lock", "Lock device"}, {"restart", "Restart device"}, {"erase", "Erase device"}} {
		verb := m.verb
		ops = append(ops, actions.Op{
			Name: verb, Label: m.label, Path: []string{"jc", "devices", verb}, Resources: devRes,
			Multi: verb != "erase", // a wipe is reviewed one device at a time
			Done:  actions.StatusQueued,
			Build: perID(func(id string) actions.Request { return deviceMDMRequest(id, verb) }, map[string]any{"action": verb}, nil, nil),
		})
	}
	ops = append(ops,
		actions.Op{Name: "delete", Label: "Delete device", Path: []string{"jc", "devices", "delete"}, Resources: devRes, Multi: true, Done: actions.StatusAccepted,
			Build: perID(deviceDeleteRequest, map[string]any{"action": "delete"}, nil, nil)},
		actions.Op{Name: "run", Label: "Run command", Path: []string{"jc", "commands", "run"}, Resources: []string{"commands"},
			TargetKinds: []string{"device", "device_group"}, Done: actions.StatusQueued, Build: buildCommandRun},
	)
	graphRes := []string{"users", "devices", "user-groups", "device-groups", "apps"}
	for _, g := range []struct{ name, label, op string }{{"bind", "Add association", "add"}, {"unbind", "Remove association", "remove"}} {
		op := g.op
		ops = append(ops, actions.Op{
			Name: g.name, Label: g.label, Path: []string{"jc", "graph", g.name}, Resources: graphRes,
			TargetsFor: func(resource string) []string { return graph.TargetsFor(graphSourceOf(resource)) },
			Done:       actions.StatusApplied,
			Build: func(ctx context.Context, rd actions.Reader, p actions.Params) (actions.Built, error) {
				return buildGraph(ctx, rd, p, op)
			},
		})
	}
	for _, res := range []struct{ resource, kind string }{{"users", "user_group"}, {"devices", "device_group"}} {
		ops = append(ops, actions.Op{
			Name: "add-to-group", Label: "Add to group", Path: []string{"jc", "groups", "add-member"}, Resources: []string{res.resource}, Multi: true,
			TargetKinds: []string{res.kind}, Done: actions.StatusApplied, Build: buildGroupAdd,
		})
	}
	return ops
}

func graphResourceOf(kind string) string {
	return map[string]string{"user": "users", "device": "devices", "user_group": "user-groups", "device_group": "device-groups", "application": "apps"}[kind]
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func graphSourceOf(resource string) string {
	return map[string]string{"users": "user", "devices": "device", "user-groups": "user_group", "device-groups": "device_group", "apps": "application"}[resource]
}

func buildCommandRun(ctx context.Context, rd actions.Reader, p actions.Params) (actions.Built, error) {
	var b actions.Built
	if len(p.IDs) != 1 {
		return b, errors.New("run exactly one command")
	}
	_, name, err := tuiSubjects["commands"].read(ctx, rd, p.IDs[0])
	if err != nil {
		return b, err
	}
	var systems, groups []string
	// The plan shows the target explicitly: the real body carries it in an array,
	// which the display redaction would otherwise hide.
	switch p.Target.Kind {
	case "device":
		_, dev, err := tuiSubjects["devices"].read(ctx, rd, p.Target.ID)
		if err != nil {
			return b, err
		}
		systems = []string{p.Target.ID}
		b.After = map[string]any{"device": p.Target.ID, "deviceName": dev}
		b.Also = []string{labelled("device", p.Target.ID, dev)}
	case "device_group":
		_, grp, err := tuiSubjects["device-groups"].read(ctx, rd, p.Target.ID)
		if err != nil {
			return b, err
		}
		groups = []string{p.Target.ID}
		b.After = map[string]any{"deviceGroup": p.Target.ID, "deviceGroupName": grp}
		b.Also = []string{labelled("device group", p.Target.ID, grp)}
	default:
		return b, fmt.Errorf("commands run needs a device or device_group target, not %q", p.Target.Kind)
	}
	b.Name = name
	b.Steps = []actions.Step{{ID: p.IDs[0], Req: commandRunRequest(p.IDs[0], systems, groups)}}
	return b, nil
}

// labelled renders "noun ID (name)" for the plan's target line.
func labelled(noun, id, name string) string {
	if name == "" {
		return noun + " " + id
	}
	return noun + " " + id + " (" + name + ")"
}

func buildGraph(ctx context.Context, rd actions.Reader, p actions.Params, op string) (actions.Built, error) {
	var b actions.Built
	source := graphSourceOf(p.Resource)
	if source == "" || len(p.IDs) != 1 {
		return b, errors.New("graph changes take exactly one source object")
	}
	if !graph.IsValidTarget(source, p.Target.Kind) {
		return b, graph.ErrInvalidTarget(source, p.Target.Kind)
	}
	_, name, err := tuiSubjects[p.Resource].read(ctx, rd, p.IDs[0])
	if err != nil {
		return b, err
	}
	b.Name = name
	after := map[string]any{"op": op, "from": source, "type": graph.APITarget(p.Target.Kind), "id": p.Target.ID}
	// The link's other end is shown by name; a read failure falls back to the ID.
	toName := ""
	if res := graphResourceOf(p.Target.Kind); res != "" {
		_, toName, _ = tuiSubjects[res].read(ctx, rd, p.Target.ID)
	}
	if toName != "" {
		after["toName"] = toName
	}
	b.After = after
	b.Also = []string{labelled(strings.ReplaceAll(p.Target.Kind, "_", " "), p.Target.ID, toName)}
	if op == "remove" {
		// The typed phrase names both ends of the link being removed.
		b.Name = "unbind " + firstNonEmpty(name, p.IDs[0]) + " from " + firstNonEmpty(toName, p.Target.ID)
	}
	b.Steps = []actions.Step{{ID: p.IDs[0], Req: graphManageRequest(source, p.IDs[0], op, p.Target.Kind, p.Target.ID)}}
	return b, nil
}

// groupAddRequest mirrors `jc groups add-member` (internal/cmd/groups.go is
// outside this adapter's ownership, so the wire shape is pinned by contract
// tests instead of a shared builder).
func groupAddRequest(kind, groupID, memberID string) actions.Request {
	if kind == "user_group" {
		return actions.Request{API: actions.V2, Call: actions.Create, Path: "/usergroups/" + groupID + "/members",
			Body: map[string]string{"op": "add", "type": "user", "id": memberID}}
	}
	return actions.Request{API: actions.V2, Call: actions.Create, Path: "/systemgroups/" + groupID + "/membership",
		Body: map[string]string{"op": "add", "type": "system", "id": memberID}}
}

func buildGroupAdd(ctx context.Context, rd actions.Reader, p actions.Params) (actions.Built, error) {
	var b actions.Built
	res := "user-groups"
	memberType := "user"
	if p.Target.Kind == "device_group" {
		res, memberType = "device-groups", "system"
	}
	_, group, err := tuiSubjects[res].read(ctx, rd, p.Target.ID)
	if err != nil {
		return b, err
	}
	b.After = map[string]any{"op": "add", "type": memberType, "group": p.Target.ID, "groupName": group}
	for _, id := range p.IDs {
		b.Steps = append(b.Steps, actions.Step{ID: id, Req: groupAddRequest(p.Target.Kind, p.Target.ID, id),
			// 409 means already a member; the CLI treats it as success too.
			Tolerate: func(err error) bool { e, ok := asAPIError(err); return ok && e.StatusCode == 409 }})
	}
	return b, nil
}
