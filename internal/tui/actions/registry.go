package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/TheJumpCloud/jc-cli/internal/resolve"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

// Step is one write of a previewed plan.
type Step struct {
	ID  string // the stable target the step belongs to
	Req Request
	// Tolerate reports an error that still counts as done (for example 409
	// "already a member", which the CLI also treats as success).
	Tolerate func(error) bool
}

// Built is the pure product of Op.Build: what to show and what to send.
type Built struct {
	Name          string // exact target name for the typed phrase; empty falls back to the ID
	Before, After any    // JSON-serializable display state; After is the plan payload
	Steps         []Step
	// Also lists extra targets (for example the device a command runs on) shown
	// beside the action's own targets. Display only: never authorized or sent.
	Also []string
	// Verify reads back the postcondition after every step succeeded; an error
	// means the API said OK but the change did not land (v1 writes can do that).
	Verify func(ctx context.Context, rd Reader) error
}

// Op is a registered operation. Path is the canonical CLI leaf it mirrors; its
// class comes from the session's manifest lookup, never from the Op.
type Op struct {
	Name, Label string
	Path        []string // e.g. {"jc","users","lock"}
	Resources   []string // TUI resource keys it applies to
	Multi       bool     // accepts more than one ID
	// Done is the status a fully accepted run reports: StatusApplied (default),
	// StatusAccepted or StatusQueued. Asynchronous endpoints must not be Applied.
	Done        string
	TargetKinds []string // explicit target required; see Action.WithTarget
	// TargetsFor, when set, narrows TargetKinds per resource (graph validity differs per source).
	TargetsFor func(resource string) []string
	Sensitive  []string // plan payload paths to redact
	Build      func(ctx context.Context, rd Reader, p Params) (Built, error)
}

// Params is what a Build function is asked to plan.
type Params struct {
	Resource string
	IDs      []string
	Target   Target
}

func (o Op) kinds(resource string) []string {
	if o.TargetsFor != nil {
		return o.TargetsFor(resource)
	}
	return o.TargetKinds
}

const maxOutstanding = 64

type entry struct {
	op    Op
	built Built
	act   session.Action
	plan  *session.Plan
	nonce string
}

// Registry is the Provider: ops plus pinned clients, bound to one session.
type Registry struct {
	sess    *session.Session
	clients Clients
	ops     []Op

	mu      sync.Mutex
	byPlan  map[*session.Plan]*entry
	byNonce map[string]*entry
	order   []*entry
}

// New returns a Provider for s. With a nil session it offers nothing.
func New(s *session.Session, c Clients, ops []Op) *Registry {
	return &Registry{sess: s, clients: c, ops: append([]Op(nil), ops...), byPlan: map[*session.Plan]*entry{}, byNonce: map[string]*entry{}}
}

func path(op Op) string { return strings.Join(op.Path, " ") }

// writeClass returns the manifest class of op when it is a tenant write.
func (r *Registry) writeClass(op Op) (string, bool) {
	c, ok := r.sess.Class(path(op))
	return c, ok && (c == "mutating" || c == "destructive")
}

// For lists the operations available for resource and ids. Nothing is offered
// to a session that may not write, or for an unknown or invalid ID.
func (r *Registry) For(resource string, ids []string) []Action {
	if r == nil || !r.sess.Writable() {
		return nil
	}
	ids = cleanIDs(ids)
	if len(ids) == 0 {
		return nil
	}
	var out []Action
	for _, op := range r.ops {
		class, ok := r.writeClass(op)
		if !ok || !contains(op.Resources, resource) || (!op.Multi && len(ids) != 1) {
			continue
		}
		kinds := op.kinds(resource)
		if (len(op.TargetKinds) > 0 || op.TargetsFor != nil) && len(kinds) == 0 {
			continue
		}
		out = append(out, r.action(op, class, resource, ids, kinds, Target{}, len(kinds) == 0))
	}
	return out
}

func (r *Registry) action(op Op, class, resource string, ids, kinds []string, t Target, ready bool) Action {
	a := Action{Name: op.Name, Label: op.Label, Class: class, Destructive: class == "destructive", TargetKinds: append([]string(nil), kinds...)}
	a.Preview = func(ctx context.Context) (*session.Plan, error) {
		if !ready {
			return nil, errors.New("this action needs a target")
		}
		return r.preview(ctx, op, Params{Resource: resource, IDs: ids, Target: t})
	}
	a.Execute = func(ctx context.Context, p *session.Plan) (Result, error) { return r.execute(ctx, p) }
	a.Run = func(ctx context.Context, act session.Action) (Result, error) { return r.run(ctx, act) }
	if len(kinds) > 0 {
		a.bind = func(t Target) Action {
			return r.action(op, class, resource, ids, kinds, t, contains(kinds, t.Kind) && resolve.IsID(t.ID))
		}
	}
	return a
}

func (r *Registry) preview(ctx context.Context, op Op, p Params) (*session.Plan, error) {
	if !r.sess.Writable() {
		return nil, errors.New("this profile does not permit tenant writes")
	}
	if _, ok := r.writeClass(op); !ok {
		return nil, fmt.Errorf("%s is not a classified write", path(op))
	}
	b, err := op.Build(ctx, r.clients, p)
	if err != nil {
		return nil, err
	}
	if len(b.Steps) == 0 {
		return nil, errors.New("nothing to do")
	}
	payload, err := json.Marshal(b.After)
	if err != nil {
		return nil, err
	}
	before, err := json.Marshal(b.Before)
	if err != nil {
		return nil, err
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(raw[:])
	act := session.NewAction(op.Path, p.IDs, payload, op.Sensitive...)
	// The token rides in the action's own (hashed, never displayed) preview text,
	// so only the holder of the confirmed action can present it to Run.
	act.Preview += "\nToken: " + nonce
	plan := session.NewPlan(r.sess, act, before, b.Name, op.Sensitive...)
	plan.AlsoShow(b.Also...)
	e := &entry{op: op, built: b, act: act, plan: plan, nonce: nonce}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byPlan[plan], r.byNonce[nonce] = e, e
	r.order = append(r.order, e)
	for len(r.order) > maxOutstanding { // shortcut: oldest unconfirmed previews expire; raise if screens hold more open plans
		r.drop(r.order[0])
	}
	return plan, nil
}

// drop must hold r.mu.
func (r *Registry) drop(e *entry) {
	delete(r.byPlan, e.plan)
	delete(r.byNonce, e.nonce)
	for i, o := range r.order {
		if o == e {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
}

// claim consumes the token: after it returns, no later call can find e.
func (r *Registry) claim(e *entry) {
	r.mu.Lock()
	r.drop(e)
	r.mu.Unlock()
}

var errNotIssued = errors.New("plan was not issued by this provider, or was already used")

func (r *Registry) execute(ctx context.Context, p *session.Plan) (Result, error) {
	r.mu.Lock()
	e := r.byPlan[p]
	if e != nil {
		r.drop(e)
	}
	r.mu.Unlock()
	if e == nil {
		return Result{}, errNotIssued
	}
	var got session.Action
	if err := p.Execute(r.sess, func(a session.Action) { got = a }); err != nil {
		return Result{}, err
	}
	return r.perform(ctx, e, got)
}

func (r *Registry) run(ctx context.Context, a session.Action) (Result, error) {
	i := strings.LastIndex(a.Preview, "\nToken: ")
	if i < 0 {
		return Result{}, errNotIssued
	}
	r.mu.Lock()
	e := r.byNonce[a.Preview[i+len("\nToken: "):]]
	if e != nil {
		r.drop(e)
	}
	r.mu.Unlock()
	if e == nil {
		return Result{}, errNotIssued
	}
	// The plan's one-time authorization was consumed upstream; policy is rechecked now.
	if err := r.sess.Check(a); err != nil {
		return Result{}, err
	}
	return r.perform(ctx, e, a)
}

func (r *Registry) perform(ctx context.Context, e *entry, a session.Action) (Result, error) {
	if !reflect.DeepEqual(a.Argv, e.act.Argv) || !reflect.DeepEqual(a.Targets, e.act.Targets) || string(a.Plan) != string(e.act.Plan) {
		return Result{}, errors.New("confirmed action does not match the previewed plan")
	}
	var res Result
	for i, s := range e.built.Steps {
		if ctx.Err() != nil {
			for _, rest := range e.built.Steps[i:] {
				res.Failed = append(res.Failed, Failure{rest.ID, "not attempted: " + ctx.Err().Error()})
			}
			break
		}
		_, err := r.clients.Do(ctx, s.Req)
		switch {
		case err == nil || (s.Tolerate != nil && s.Tolerate(err)):
			res.Done = append(res.Done, s.ID)
		default:
			res.Failed = append(res.Failed, Failure{s.ID, err.Error()})
		}
	}
	total := len(e.built.Steps)
	switch {
	case len(res.Failed) == total:
		res.Status = StatusFailed
	case len(res.Failed) > 0:
		res.Status = StatusPartial
	default:
		res.Status = e.op.Done
		if res.Status == "" {
			res.Status = StatusApplied
		}
	}
	if len(res.Failed) > 0 {
		res.Message = fmt.Sprintf("%d of %d failed", len(res.Failed), total)
		return res, errors.New(res.Message)
	}
	if e.built.Verify != nil {
		if err := e.built.Verify(ctx, r.clients); err != nil {
			res.Status = StatusUnverified
			res.Message = "JumpCloud returned success but the change was not confirmed: " + err.Error()
			return res, err
		}
	}
	switch res.Status {
	case StatusQueued:
		res.Message = fmt.Sprintf("Queued: JumpCloud accepted the request for %d target(s). It has not necessarily run; check the device or command results.", total)
	case StatusAccepted:
		res.Message = fmt.Sprintf("JumpCloud accepted the request for %d target(s); the resulting state was not verified.", total)
	default:
		res.Message = fmt.Sprintf("Applied to %d target(s).", total)
	}
	return res, nil
}

func cleanIDs(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if !resolve.IsID(id) {
			return nil // one bad ID invalidates the selection; never fall back to a subset
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
