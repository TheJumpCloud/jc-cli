package tui

import (
	"strings"
	"testing"
	"unicode"
)

var titleCaseSmallWords = map[string]bool{"of": true, "and": true, "the": true, "for": true, "to": true, "a": true, "in": true}

// Every label on Home, children included, is Title Case.
func TestT46DisplayNamesAreTitleCase(t *testing.T) {
	for _, e := range FlattenEntries(BuildRegistry()) {
		for _, w := range strings.Fields(strings.Trim(e.DisplayName, "()")) {
			w = strings.Trim(w, "()")
			if w == "" || titleCaseSmallWords[w] {
				continue
			}
			if r := []rune(w)[0]; unicode.IsLower(r) {
				t.Errorf("%s: %q is not Title Case (word %q)", e.Key, e.DisplayName, w)
			}
		}
	}
}

// Directory Integrations (the inventory) and Cloud Directories (the sub-menu)
// are different things and must not read alike.
func TestT46DirectoriesAreDistinguished(t *testing.T) {
	dirs, ok := FindEntry(BuildRegistry(), "directories")
	cloud, ok2 := FindEntry(BuildRegistry(), "cloud-directories")
	if !ok || !ok2 {
		t.Fatal("registry lost directories or cloud-directories")
	}
	if dirs.DisplayName == cloud.DisplayName || strings.HasPrefix(dirs.DisplayName, "Directories") {
		t.Errorf("names too alike: %q vs %q", dirs.DisplayName, cloud.DisplayName)
	}
	if dirs.Describe() == cloud.Describe() {
		t.Error("descriptions must differ")
	}
}

func TestT46EveryEntryHasADescription(t *testing.T) {
	for _, e := range FlattenEntries(BuildRegistry()) {
		if strings.TrimSpace(e.Describe()) == "" {
			t.Errorf("%s has no description", e.Key)
		}
	}
	for k := range descriptions {
		if _, ok := FindEntry(BuildRegistry(), k); !ok {
			t.Errorf("description for unknown key %q", k)
		}
	}
}

func TestT46FindEntryReachesChildren(t *testing.T) {
	for _, k := range []string{"gsuite", "device-assets", "reports-saved", "password-vault-folders", "access-cert-runs"} {
		if e, ok := FindEntry(BuildRegistry(), k); !ok || e.Key != k {
			t.Errorf("FindEntry(%q) = %v, %v", k, e.Key, ok)
		}
	}
	if _, ok := FindEntry(BuildRegistry(), "nope"); ok {
		t.Error("unknown key found")
	}
}

func TestT46SingularName(t *testing.T) {
	by := RegistryByKey()
	for key, want := range map[string]string{"users": "user", "policies": "policy", "device-groups": "device group",
		"directories": "directory", "apps": "application", "roles": "role", "alerts": "alert", "workflows": "workflow",
		"commands": "command", "service-accounts": "service account"} {
		if got := by[key].SingularName(); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
}

// Read-only capability follows the verbs, associations and authoring screens,
// not GraphSourceType alone.
func TestT46WriteCapable(t *testing.T) {
	by := RegistryByKey()
	for key, want := range map[string]bool{"users": true, "software": true, "workflow-templates": true,
		"recipes": true, "password-policies": true, "workday": false, "insights": false,
		"mfa-overview": false, "directories": false, "alerts": true, "policy-templates": false} {
		if got := by[key].WriteCapable(); got != want {
			t.Errorf("%s WriteCapable = %v, want %v", key, got, want)
		}
	}
	if (ResourceEntry{Key: "x", ListEndpoint: "/x", GraphSourceType: "nonsense"}).WriteCapable() {
		t.Error("an unknown graph source type has no associations to edit")
	}
}
