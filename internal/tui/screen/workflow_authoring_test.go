package screen

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/TheJumpCloud/jc-cli/internal/schema"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/workflow"
)

func workflowTestSession() *session.Session {
	return session.New(session.Options{Profile: "test", Lookup: func(string) (string, bool) { return "mutating", true }})
}

const authorTemplateDSL = `{
  "schedule": {"on": {"one": {"with": {"source": "jc_events", "type": "association_change",
     "condition": "association.connection.from.object_id in [\"REPLACE_WITH_DEVICE_GROUP_ID\"]"}}}},
  "do": [{"runCommandOnDevice": {"call": "jc_operation", "with": {
     "operationId": "postApiRuncommand", "version": 1,
     "bodyParams": {"_id": "REPLACE_WITH_COMMAND_ID"}}}}]
}`

const authorEmailDSL = `{
  "schedule": {"on": {"one": {"with": {"source": "external"}}}},
  "do": [{"mail": {"call": "sendEmailsToAddresses", "with": {
     "message": {"subject": "s", "body": "b"},
     "recipients": {"to_addresses": ["REPLACE_WITH_IT_OPS_EMAIL"]}}}}]
}`

func authorScreen(t *testing.T, dsl string) *WorkflowAuthoringScreen {
	t.Helper()
	s := NewWorkflowAuthoringScreen(workflow.Template{
		ID: "tmpl-1", Name: "Run A Command", Description: "d",
		DSL: json.RawMessage(dsl),
	})
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	return s
}

func TestWorkflowAuthoring_EditorUsesScopedEngine(t *testing.T) {
	msg := wfAuthorEditor("test.json")()
	engine, ok := msg.(tui.ScopedEngineMsg)
	if !ok || engine.Command(tui.FrameScope{}) == nil {
		t.Fatalf("expected scoped editor engine command, got %T", msg)
	}
}

func TestWorkflowAuthoring_EditorUpdatesOnlyOnMessage(t *testing.T) {
	prev := wfAuthorEditor
	t.Cleanup(func() { wfAuthorEditor = prev })
	wfAuthorEditor = func(path string) tea.Cmd {
		return func() tea.Msg {
			if err := os.WriteFile(path, []byte(authorEmailDSL), 0600); err != nil {
				return wfAuthorEditorMsg{err: err}
			}
			return wfAuthorEditorMsg{}
		}
	}
	s := authorScreen(t, authorTemplateDSL)
	_, cmd := s.openEditor()
	path := s.editorPath
	msg := cmd()
	if string(s.dsl) != authorTemplateDSL {
		t.Fatal("editor command mutated the screen")
	}
	s.Update(msg)
	if string(s.dsl) != authorEmailDSL || s.stage != wfAuthorStageReview {
		t.Fatal("editor result was not applied on update")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temporary file not removed: %v", err)
	}
}

func TestWorkflowAuthoring_RowsCarryPlaceholderKinds(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	if len(s.rows) != 2 {
		t.Fatalf("expected a row per marker, got %d", len(s.rows))
	}
	// Sorted, so the order is stable between runs.
	if s.rows[0].Marker != "REPLACE_WITH_COMMAND_ID" || s.rows[1].Marker != "REPLACE_WITH_DEVICE_GROUP_ID" {
		t.Fatalf("rows not in sorted order: %+v", s.rows)
	}
	if s.rows[0].Kind.Kind != workflow.KindCommand {
		t.Errorf("COMMAND_ID row kind = %q", s.rows[0].Kind.Kind)
	}
	// The device-group marker must NOT fall through to the user-group rule.
	if s.rows[1].Kind.Kind != workflow.KindDeviceGroup {
		t.Errorf("DEVICE_GROUP_ID row kind = %q, want device-group", s.rows[1].Kind.Kind)
	}
}

func TestWorkflowAuthoring_NameStageRejectsEmpty(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	s.input.SetValue("   ")
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if s.stage != wfAuthorStageName {
		t.Error("an empty name must not advance the flow")
	}
	if s.err == "" {
		t.Error("an empty name should say why it was rejected")
	}
}

func TestWorkflowAuthoring_CannotContinueWithUnfilledMarkers(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	s.input.SetValue("My Workflow")
	s.Update(tea.KeyMsg{Type: tea.KeyEnter}) // name -> fill

	s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if s.stage != wfAuthorStageFill {
		t.Errorf("continuing with unfilled markers must stay on the fill stage, got %v", s.stage)
	}
	if !strings.Contains(s.err, "COMMAND_ID") {
		t.Errorf("the error should name what is missing, got %q", s.err)
	}
}

func TestWorkflowAuthoring_FillProducesACompleteDSL(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	s.rows[0].Value, s.rows[0].Display = "6139919b03c9b24d0b8f3ef1", "Restart Spooler"
	s.rows[1].Value, s.rows[1].Display = "6912793ab839ce0001735a0e", "Staging Devices"

	if err := s.applyFills(); err != nil {
		t.Fatalf("applyFills: %v", err)
	}
	if strings.Contains(string(s.dsl), "REPLACE_WITH_") {
		t.Errorf("markers survived: %s", s.dsl)
	}
	// The marker in the trigger CONDITION must be substituted too, not just
	// the one in the task parameters.
	if !strings.Contains(string(s.dsl), "6912793ab839ce0001735a0e") {
		t.Errorf("the condition's marker was not filled: %s", s.dsl)
	}

	s.validate()
	if !s.result.OK() {
		t.Errorf("the filled workflow should validate: %v", s.result.Errors())
	}
}

// The fill view shows the chosen NAME, with the resolved ID alongside — an
// operator should not have to recognise a 24-hex string.
func TestWorkflowAuthoring_FillViewShowsNamesNotIDs(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	s.stage = wfAuthorStageFill
	s.rows[0].Value, s.rows[0].Display = "6139919b03c9b24d0b8f3ef1", "Restart Spooler"

	view := s.View()
	if !strings.Contains(view, "Restart Spooler") {
		t.Errorf("the chosen name should be shown:\n%s", view)
	}
	if !strings.Contains(view, "6139919b03c9b24d0b8f3ef1") {
		t.Errorf("the resolved ID should be shown alongside:\n%s", view)
	}
	// An unanswered row should say what it wants.
	if !strings.Contains(view, "a JumpCloud device group") {
		t.Errorf("an unfilled row should describe what it expects:\n%s", view)
	}
}

func TestWorkflowAuthoring_ReviewBlocksCreateWhenInvalid(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	// Never filled, so validation fails on the placeholders.
	s.validate()
	s.stage = wfAuthorStageReview
	s.roleName = "Read Only"

	if s.result.OK() {
		t.Fatal("an unfilled template must not validate")
	}
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if s.stage == wfAuthorStageCreating {
		t.Error("Enter must not create while validation is failing")
	}

	view := s.View()
	if !strings.Contains(view, "cannot create") {
		t.Errorf("review should say creation is blocked:\n%s", view)
	}
	if strings.Contains(view, "Enter create") {
		t.Errorf("the footer must not offer create while invalid:\n%s", view)
	}
}

// A side-effecting workflow needs a second, explicit confirmation — the TUI
// equivalent of --allow-side-effects.
func TestWorkflowAuthoring_SideEffectsNeedExtraConfirmation(t *testing.T) {
	s := authorScreen(t, authorEmailDSL)
	s.SetSession(workflowTestSession())
	s.name = "test"
	s.rows[0].Value, s.rows[0].Display = "ops@example.com", "ops@example.com"
	if err := s.applyFills(); err != nil {
		t.Fatalf("applyFills: %v", err)
	}
	s.validate()
	if !s.result.OK() {
		t.Fatalf("this workflow is valid, just side-effecting: %v", s.result.Errors())
	}
	if len(s.result.SideEffects) == 0 {
		t.Fatal("the email step should be reported as a side effect")
	}

	s.stage = wfAuthorStageReview
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if s.stage != wfAuthorStageConfirmRisk {
		t.Fatalf("Enter should route to the risk confirmation, got %v", s.stage)
	}
	view := s.View()
	if !strings.Contains(view, "reaches outside JumpCloud") {
		t.Errorf("the confirmation should say why it is being asked:\n%s", view)
	}
	if !strings.Contains(view, "ops@example.com") {
		t.Errorf("the confirmation should name who gets mailed:\n%s", view)
	}

	// Declining goes back rather than creating.
	s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if s.stage != wfAuthorStageReview {
		t.Errorf("declining should return to review, got %v", s.stage)
	}
}

func TestWorkflowAuthoring_AdminRoleIsCalledOut(t *testing.T) {
	s := authorScreen(t, authorTemplateDSL)
	s.stage = wfAuthorStageReview
	s.roleName = "Administrator"
	s.validate()

	if !strings.Contains(s.View(), "broad standing grant") {
		t.Errorf("binding an admin role to an unattended workflow should be called out:\n%s", s.View())
	}

	s.roleName = "Read Only"
	if strings.Contains(s.View(), "broad standing grant") {
		t.Errorf("a least-privilege role should not warn:\n%s", s.View())
	}
}

func TestPickerEntryForKind(t *testing.T) {
	// Commands are a V1 resource; using the V2 client would request
	// /api/v2/commands, which does not exist.
	e, ok := pickerEntryForKind(workflow.KindCommand)
	if !ok {
		t.Fatal("commands should be pickable")
	}
	if e.ClientType != tui.ClientV1 {
		t.Errorf("commands picker must use the V1 client, got %v", e.ClientType)
	}
	if e.ListEndpoint != "/commands" {
		t.Errorf("endpoint = %q", e.ListEndpoint)
	}

	if e, ok := pickerEntryForKind(workflow.KindWorkflow); !ok || e.ResponseKey != "results" {
		t.Errorf("the workflows picker must unwrap the results envelope: %+v", e)
	}

	// Free text has no list to pick from and must fall back to a prompt.
	if _, ok := pickerEntryForKind(workflow.KindFreeText); ok {
		t.Error("free text must not offer a picker")
	}
}

func TestWorkflowAuthoring_FreeTextMarkerPromptsInstead(t *testing.T) {
	s := authorScreen(t, authorEmailDSL)
	s.stage = wfAuthorStageFill
	s.cursor = 0

	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if s.stage != wfAuthorStageFreeText {
		t.Fatalf("a free-text marker should open a prompt, got %v", s.stage)
	}
	if !strings.Contains(s.View(), "an email address to notify") {
		t.Errorf("the prompt should describe what is wanted:\n%s", s.View())
	}

	s.input.SetValue("ops@example.com")
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if s.rows[0].Value != "ops@example.com" {
		t.Errorf("the typed value should be recorded, got %q", s.rows[0].Value)
	}
	if s.stage != wfAuthorStageFill {
		t.Errorf("accepting should return to the fill list, got %v", s.stage)
	}
}

// A blank start must be usable immediately: the scaffold validates, so the
// operator's first screen is not an error they did not cause.
func TestBlankWorkflowAuthoring_StartsFromAValidScaffold(t *testing.T) {
	s := NewBlankWorkflowAuthoringScreen()
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 50})

	if len(s.rows) != 0 {
		t.Errorf("a scaffold has nothing to fill in, got %d rows", len(s.rows))
	}
	s.validate()
	if !s.result.OK() {
		t.Fatalf("the scaffold must validate: %v", s.result.Errors())
	}
	if len(s.result.SideEffects) != 0 {
		t.Errorf("an unedited scaffold must not reach outside JumpCloud: %+v", s.result.SideEffects)
	}
}

// With nothing to fill, naming should go straight to the role picker rather
// than showing an empty fill list.
func TestBlankWorkflowAuthoring_NameSkipsToRole(t *testing.T) {
	s := NewBlankWorkflowAuthoringScreen()
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 50})

	s.input.SetValue("From Scratch")
	s.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if s.stage != wfAuthorStageRole {
		t.Errorf("with no placeholders the flow should go to the role picker, got stage %v", s.stage)
	}
	if s.name != "From Scratch" {
		t.Errorf("name = %q", s.name)
	}
}

// The header must say where the DSL came from, so a blank start does not look
// like a template with a missing name.
func TestBlankWorkflowAuthoring_HeaderSaysScaffold(t *testing.T) {
	s := NewBlankWorkflowAuthoringScreen()
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	s.stage = wfAuthorStageFill

	view := s.View()
	if !strings.Contains(view, "blank scaffold") {
		t.Errorf("the header should say this is a blank start:\n%s", view)
	}
	// And it should point at the escape hatch, which is the whole point.
	if !strings.Contains(view, "press e at the review step") {
		t.Errorf("the header should point at $EDITOR:\n%s", view)
	}
}

// Press the KEY, not just the constructor — the lesson from the AD binding
// that shipped uncalled.
func TestList_NKeyOnTemplatesStartsBlankAuthoring(t *testing.T) {
	entry := tui.ResourceEntry{
		Key:         "workflow-templates",
		DisplayName: "Workflow Templates",
		Schema:      schema.ResourceSchema{Resource: "workflow-templates", Verbs: []string{"list", "get"}},
	}
	l := NewListScreen(entry)
	l.SetSession(workflowTestSession())
	l.Update(tea.WindowSizeMsg{Width: 120, Height: 50})

	_, cmd := l.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if cmd == nil {
		t.Fatal("n on the templates list must start a blank workflow")
	}
	push, ok := cmd().(tui.PushScreenMsg)
	if !ok {
		t.Fatalf("expected a screen push, got %T", cmd())
	}
	author, ok := push.Screen.(*WorkflowAuthoringScreen)
	if !ok {
		t.Fatalf("expected the authoring screen, got %T", push.Screen)
	}
	if author.template.Name != "" {
		t.Errorf("a blank start should carry no template name, got %q", author.template.Name)
	}

	// And the key must reach the status bar, which is where an operator
	// looks for keys. A hint buried in the screen body is not discoverable.
	if got := l.HelpKeys(); !strings.Contains(got, "n:new workflow") {
		t.Errorf("HelpKeys = %q; the templates list must advertise n", got)
	}
}

// n on a list/get resource that is NOT workflow templates must stay inert,
// rather than opening a workflow authoring screen from an unrelated list.
func TestList_NKeyStaysInertElsewhere(t *testing.T) {
	entry := tui.ResourceEntry{
		Key:         "workflow-runs",
		DisplayName: "Workflow Runs",
		Schema:      schema.ResourceSchema{Resource: "workflow-runs", Verbs: []string{"list", "get"}},
	}
	l := NewListScreen(entry)
	l.Update(tea.WindowSizeMsg{Width: 120, Height: 50})

	if _, cmd := l.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}}); cmd != nil {
		if _, isPush := cmd().(tui.PushScreenMsg); isPush {
			t.Error("n must not start workflow authoring from an unrelated list")
		}
	}
	if got := l.HelpKeys(); strings.Contains(got, "new workflow") {
		t.Errorf("an unrelated list must not advertise the key, HelpKeys = %q", got)
	}
}
