package screen

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
	"github.com/TheJumpCloud/jc-cli/internal/bundle"
	"github.com/TheJumpCloud/jc-cli/internal/resolve"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
)

// bundleApplyStage tracks the apply flow's state machine.
type bundleApplyStage int

const (
	bundleApplyStageGroup    bundleApplyStage = iota // optional device-group input
	bundleApplyStagePlanning                         // BuildApplyPlan running (read-only)
	bundleApplyStagePlan                             // plan shown, awaiting y/esc
	bundleApplyStageApplying                         // Execute running
	bundleApplyStageDone                             // result or failure shown
)

// BundleApplyScreen drives apply as staged flow: optional device
// group → plan preview (BuildApplyPlan, read-only — validation,
// template resolution, conflict pre-flight all happen here) → explicit
// y confirm → Execute → result. Reuses the exact orchestration the
// CLI and MCP run; nothing is re-implemented.
type BundleApplyScreen struct {
	session       *session.Session
	action        session.Action
	reviewed      string // plan digest shown to the user
	authorization *session.Authorization
	bundle        *bundle.Bundle
	stage         bundleApplyStage

	groupInput textinput.Model
	spinner    spinner.Model

	plan   *bundle.ApplyPlan
	result *bundle.ApplyResult
	err    string

	// scroll offsets the plan/result body so long output stays
	// readable and the confirm/footer line never scrolls off.
	scroll int

	width, height int
}

// bundlePlanMsg carries BuildApplyPlan's outcome.
type bundlePlanMsg struct {
	plan *bundle.ApplyPlan
	err  error
}

// bundleApplyDoneMsg carries Execute's outcome. result may be non-nil
// even on error (partial failure: everything already created).
type bundleApplyDoneMsg struct {
	result *bundle.ApplyResult
	err    error
}

func NewBundleApplyScreen(b *bundle.Bundle) *BundleApplyScreen {
	ti := textinput.New()
	ti.Placeholder = "Device group name or ID (empty = create policies + group only)"
	ti.CharLimit = 128
	ti.Focus()

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = style.Spinner

	return &BundleApplyScreen{bundle: b, groupInput: ti, spinner: sp}
}

// doneBodyLines is the windowable body of the success stage — the
// created-resources list plus the optional device-group-bound note.
// Both the scroll clamp and the View use it so the clamp bound can
// never drift from the rendered length (Cursor Bugbot, PR #91).
func (s *BundleApplyScreen) doneBodyLines() []string {
	if s.result == nil {
		return nil
	}
	lines := make([]string, 0, len(s.result.Created)+2)
	for _, c := range s.result.Created {
		lines = append(lines, fmt.Sprintf("  %-13s %-50s %s", c.Kind, c.Name, c.ID))
	}
	if s.result.Bound {
		lines = append(lines, "", "  Device group bound to the policy group.")
	}
	return lines
}

func (s *BundleApplyScreen) Title() string { return "Apply bundle: " + s.bundle.Name }

func (s *BundleApplyScreen) TextInputActive() bool { return s.stage == bundleApplyStageGroup }

func (s *BundleApplyScreen) Init() tea.Cmd { return textinput.Blink }

// planCmd resolves the (optional) device group and builds the apply
// plan — all read-only tenant calls.
func (s *BundleApplyScreen) planCmd(group string) tea.Cmd {
	b := s.bundle
	return func() tea.Msg {
		client, err := newV2ClientForBundles()
		if err != nil {
			return bundlePlanMsg{err: fmt.Errorf("building v2 client: %w", err)}
		}
		cat, err := apple_mdm.Default()
		if err != nil {
			return bundlePlanMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		opts := bundle.ApplyOptions{}
		if group != "" {
			id, err := resolve.NewV2Resolver(client).Resolve(ctx, group, resolve.DeviceGroupConfig)
			if err != nil {
				return bundlePlanMsg{err: fmt.Errorf("resolving device group %q: %w", group, err)}
			}
			opts.DeviceGroupID, opts.DeviceGroupName = id, group
		}
		p, err := bundle.BuildApplyPlan(ctx, client, b, cat, opts)
		if err != nil {
			return bundlePlanMsg{err: err}
		}
		return bundlePlanMsg{plan: p}
	}
}

func (s *BundleApplyScreen) SetSession(v *session.Session) { s.session = v; s.authorization = nil }

// planAction binds the authorization to the plan's exact canonical bytes
// (every policy body, group and target), not to a summary of it.
func planAction(b *bundle.Bundle, p *bundle.ApplyPlan) (session.Action, string, error) {
	raw, digest, err := p.Canonical()
	if err != nil {
		return session.Action{}, "", err
	}
	a := session.NewAction([]string{"jc", "bundle", "apply"}, []string{b.Name}, raw)
	// Apple policy bodies carry the whole mobileconfig as one base64 string
	// (Wi-Fi passwords, certificates), which a key-based redactor cannot see
	// into. The preview is therefore built from the step summaries only and
	// never from the bodies; the digest still binds authorization to them.
	var pv strings.Builder
	for _, st := range p.Steps {
		fmt.Fprintf(&pv, "%s %s - %s\n", st.Kind, st.Name, st.Detail)
	}
	fmt.Fprintf(&pv, "Policy bodies are not shown (SHA-256 %s)", digest)
	a.Preview = pv.String()
	return a, digest, nil
}

// executeCmd consumes the single-use authorization against the plan as it
// is now, then runs it pinned to the digest that was reviewed; a plan that
// changed in between is refused by Consume or by ExecuteReviewed.
func (s *BundleApplyScreen) executeCmd() tea.Cmd {
	authorization, currentSession := s.authorization, s.session
	plan, b, reviewed := s.plan, s.bundle, s.reviewed
	s.authorization = nil
	return func() tea.Msg {
		action, _, err := planAction(b, plan)
		if err != nil {
			return bundleApplyDoneMsg{err: err}
		}
		if err := authorization.Consume(currentSession, action); err != nil {
			return bundleApplyDoneMsg{err: err}
		}
		client, err := newV2ClientForBundles()
		if err != nil {
			return bundleApplyDoneMsg{err: fmt.Errorf("building v2 client: %w", err)}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		res, err := plan.ExecuteReviewed(ctx, client, reviewed)
		return bundleApplyDoneMsg{result: res, err: err}
	}
}

func (s *BundleApplyScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = m.Width, m.Height
		return s, nil

	case spinner.TickMsg:
		if s.stage == bundleApplyStagePlanning || s.stage == bundleApplyStageApplying {
			var cmd tea.Cmd
			s.spinner, cmd = s.spinner.Update(m)
			return s, cmd
		}
		return s, nil

	case bundlePlanMsg:
		if m.err != nil {
			s.stage = bundleApplyStageDone
			s.err = m.err.Error()
			return s, nil
		}
		s.plan = m.plan
		action, digest, err := planAction(s.bundle, s.plan)
		if err == nil {
			err = s.session.Check(action)
		}
		if err != nil {
			s.stage = bundleApplyStageDone
			s.err = fmt.Sprintf("Profile %q blocked write: %v", workflowProfile(s.session), err)
			return s, nil
		}
		s.action, s.reviewed = action, digest
		s.stage = bundleApplyStagePlan
		return s, nil

	case bundleApplyDoneMsg:
		s.stage = bundleApplyStageDone
		s.result = m.result
		if m.err != nil {
			s.err = m.err.Error()
		}
		return s, nil

	case tea.KeyMsg:
		switch s.stage {
		case bundleApplyStageGroup:
			switch m.String() {
			case "esc":
				return s, func() tea.Msg { return tui.PopScreenMsg{} }
			case "enter":
				s.stage = bundleApplyStagePlanning
				return s, tea.Batch(s.spinner.Tick, s.planCmd(strings.TrimSpace(s.groupInput.Value())))
			default:
				var cmd tea.Cmd
				s.groupInput, cmd = s.groupInput.Update(m)
				return s, cmd
			}
		case bundleApplyStagePlan:
			switch m.String() {
			case "esc":
				return s, func() tea.Msg { return tui.PopScreenMsg{} }
			case "y":
				var err error
				s.authorization, err = s.session.Authorize(s.action)
				if err != nil {
					s.stage = bundleApplyStageDone
					s.err = fmt.Sprintf("Profile %q blocked write: %v", workflowProfile(s.session), err)
					return s, nil
				}
				s.stage = bundleApplyStageApplying
				return s, tea.Batch(s.spinner.Tick, s.executeCmd())
			case "up", "k":
				s.scroll = clampScroll(s.scroll-1, len(s.plan.Steps))
			case "down", "j":
				s.scroll = clampScroll(s.scroll+1, len(s.plan.Steps))
			}
		case bundleApplyStageDone:
			switch m.String() {
			case "esc", "enter":
				return s, func() tea.Msg { return tui.PopScreenMsg{} }
			case "up", "k":
				s.scroll = clampScroll(s.scroll-1, len(s.doneBodyLines()))
			case "down", "j":
				s.scroll = clampScroll(s.scroll+1, len(s.doneBodyLines()))
			}
		}
	}
	return s, nil
}

func (s *BundleApplyScreen) View() string {
	var b strings.Builder
	switch s.stage {
	case bundleApplyStageGroup:
		fmt.Fprintln(&b, style.Subtitle.Render(fmt.Sprintf(
			"Apply %s v%s (%d policy units)", s.bundle.Name, s.bundle.Version, len(s.bundle.Policies))))
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "  Bind to a device group (optional):")
		fmt.Fprintln(&b, "  "+s.groupInput.View())
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, style.Subtitle.Render("Enter preview plan · Esc cancel"))

	case bundleApplyStagePlanning:
		fmt.Fprintln(&b, s.spinner.View()+" Building apply plan (validating, resolving templates, checking for name conflicts)...")

	case bundleApplyStagePlan:
		fmt.Fprintln(&b, style.SectionHeader.Render(fmt.Sprintf("Plan: %d steps — nothing created yet", len(s.plan.Steps))))
		fmt.Fprintln(&b)
		lines := make([]string, 0, len(s.plan.Steps))
		for _, st := range s.plan.Steps {
			lines = append(lines, fmt.Sprintf("  %-13s %s — %s", st.Kind, st.Name, st.Detail))
		}
		fmt.Fprintln(&b, renderWindowed(lines, s.scroll, s.height, 4))
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, style.Subtitle.Render("↑/↓ scroll · y apply · Esc cancel"))

	case bundleApplyStageApplying:
		fmt.Fprintln(&b, s.spinner.View()+" Applying (create-only; a failure stops and reports, nothing is rolled back)...")

	case bundleApplyStageDone:
		if s.err != "" {
			fmt.Fprintln(&b, style.Error.Render("Apply failed:"))
			fmt.Fprintln(&b, "  "+wrapTUIText(s.err, s.width-4))
		} else {
			fmt.Fprintln(&b, style.Success.Render(fmt.Sprintf(
				"Applied %s v%s: %d objects created", s.bundle.Name, s.bundle.Version, len(s.result.Created))))
			fmt.Fprintln(&b)
			fmt.Fprintln(&b, renderWindowed(s.doneBodyLines(), s.scroll, s.height, 4))
		}
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, style.Subtitle.Render("↑/↓ scroll · Enter/Esc back"))
	}
	return b.String()
}
