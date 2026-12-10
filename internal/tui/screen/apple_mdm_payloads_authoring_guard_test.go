package screen

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
)

func TestMDMWriteGuards(t *testing.T) {
	readonly := session.New(session.Options{Profile: "restricted", Role: "read_only", Lookup: func(string) (string, bool) { return "mutating", true }})
	good := mdmTestSession()
	apple := NewAppleMDMPayloadsFormScreen(apple_mdm.Payload{})
	author := NewAppleMDMPayloadsAuthoringScreen(apple_mdm.Payload{})
	oma := NewWindowsMDMOMAURIFormScreen(draftWith(testCSPSettings()[0]))
	registry := NewWindowsMDMRegistryFormScreen()
	tests := []struct {
		name    string
		setup   func(*session.Session)
		confirm func() bool
		edit    func()
		preview func() string
	}{
		{"apple", func(s *session.Session) {
			apple.SetSession(s)
			apple.policyName = "policy"
			apple.mobileconfig = []byte("password-secret")
			apple.stage = mdmFormStagePreview
			apple.writePlan = apple.mdmAction()
		}, apple.authorizeMDM, func() { apple.policyName = "changed" }, func() string { return apple.writePlan.Preview }},
		{"author", func(s *session.Session) {
			author.SetSession(s)
			author.policyName = "policy"
			author.mobileconfig = []byte("password-secret")
			author.stage = authorStagePreview
			author.writePlan = author.mdmAction()
		}, author.authorizeMDM, func() { author.policyName = "changed" }, func() string { return author.writePlan.Preview }},
		{"oma", func(s *session.Session) {
			oma.SetSession(s)
			oma.policyName = "policy"
			oma.stage = mdmFormStagePreview
			oma.writePlan = oma.mdmAction()
		}, oma.authorizeMDM, func() { oma.policyName = "changed" }, func() string { return oma.writePlan.Preview }},
		{"registry", func(s *session.Session) {
			registry.SetSession(s)
			registry.policyName = "policy"
			registry.stage = mdmFormStagePreview
			registry.writePlan = registry.mdmAction()
		}, registry.authorizeMDM, func() { registry.policyName = "changed" }, func() string { return registry.writePlan.Preview }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.setup(nil)
			if tt.confirm() {
				t.Fatal("missing session allowed")
			}
			tt.setup(readonly)
			if tt.confirm() {
				t.Fatal("read-only allowed")
			}
			tt.setup(good)
			if strings.Contains(tt.preview(), "password-secret") {
				t.Fatal("secret in preview")
			}
			tt.edit()
			if tt.confirm() {
				t.Fatal("changed plan allowed")
			}
			tt.setup(good)
			if !tt.confirm() {
				t.Fatal("valid confirmation rejected")
			}
		})
	}
}
