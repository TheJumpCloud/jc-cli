package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

var (
	scopeA = PinScope{Profile: "prod", OrgID: "org-a", Region: "us"}
	scopeB = PinScope{Profile: "prod", OrgID: "org-b", Region: "us"}
)

// pinEnv points JC_CONFIG at a temp file (optionally pre-filled) and Inits viper.
func pinEnv(t *testing.T, content string) string {
	t.Helper()
	resetViper()
	t.Cleanup(resetViper)
	dir := t.TempDir()
	path := filepath.Join(dir, "jc", "config.yaml")
	t.Setenv("JC_CONFIG", path)
	if content != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return path
}

// restart simulates a new process: fresh viper, same file.
func restart(t *testing.T) {
	t.Helper()
	resetViper()
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
}

func mustLoad(t *testing.T, s PinScope) []Pin {
	t.Helper()
	p, err := LoadPins(s)
	if err != nil {
		t.Fatalf("LoadPins: %v", err)
	}
	return p
}

func ids(pins []Pin) []string {
	var out []string
	for _, p := range pins {
		out = append(out, p.ID)
	}
	return out
}

func newPins() []Pin {
	return []Pin{
		ResourcePin("devices"),
		ObjectPin(scopeA, "users", "5f1c", "jdoe"),
		QueryPin(scopeA, "devices", "Stale Macs", "mac", []PinFilter{{"os", "eq", "macOS"}}, "-lastContact"),
		ResourcePin("users"),
	}
}

func TestPins_LegacyRoundTrip(t *testing.T) {
	path := pinEnv(t, "tui:\n  bookmarks: [users, devices, users, \"  \", groups]\n")
	got := mustLoad(t, PinScope{})
	if want := []string{"resource:users", "resource:devices", "resource:groups"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("legacy load = %v, want %v (order kept, deduped)", ids(got), want)
	}
	if !reflect.DeepEqual(TUIBookmarks(), []string{"users", "devices", "groups"}) {
		t.Fatalf("TUIBookmarks = %v", TUIBookmarks())
	}
	// Load alone must not touch the file.
	before, _ := os.ReadFile(path)
	mustLoad(t, scopeA)
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("LoadPins wrote the file")
	}
	// Save migrates; legacy key is preserved verbatim.
	if err := SavePins(scopeA, append(got, ObjectPin(scopeA, "users", "u1", "alice"))); err != nil {
		t.Fatal(err)
	}
	restart(t)
	if want := []string{"resource:users", "resource:devices", "resource:groups", "object:users:u1"}; !reflect.DeepEqual(ids(mustLoad(t, scopeA)), want) {
		t.Fatalf("after migration = %v", ids(mustLoad(t, scopeA)))
	}
	if n := len(viper.GetStringSlice("tui.bookmarks")); n != 5 {
		t.Fatalf("legacy tui.bookmarks changed: %v", viper.GetStringSlice("tui.bookmarks"))
	}
}

func TestPins_MixedAndNewRoundTrip(t *testing.T) {
	pinEnv(t, "tui:\n  bookmarks: [users]\n")
	want := newPins()
	if err := SavePins(scopeA, want); err != nil {
		t.Fatal(err)
	}
	restart(t) // restart persistence
	got := mustLoad(t, scopeA)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, want)
	}
	// Typed pins win over the legacy list once present; order is kept.
	if want := []string{"devices", "users"}; !reflect.DeepEqual(TUIBookmarks(), want) {
		t.Fatalf("TUIBookmarks = %v, want %v", TUIBookmarks(), want)
	}
	// Re-ordering persists.
	got[0], got[3] = got[3], got[0]
	if err := SavePins(scopeA, got); err != nil {
		t.Fatal(err)
	}
	restart(t)
	if !reflect.DeepEqual(mustLoad(t, scopeA), got) {
		t.Fatal("reorder not persisted")
	}
}

func TestPins_SetTUIBookmarksKeepsTypedPins(t *testing.T) {
	pinEnv(t, "")
	if err := SavePins(scopeA, newPins()); err != nil {
		t.Fatal(err)
	}
	if err := SetTUIBookmarks([]string{"groups", "groups", "users"}); err != nil {
		t.Fatal(err)
	}
	restart(t)
	// stored [devices, obj, query, users]: devices dropped, users stays in
	// place, new groups goes after the last stored resource pin.
	want := []string{"object:users:5f1c", ids(newPins())[2], "resource:users", "resource:groups"}
	if got := ids(mustLoad(t, scopeA)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if err := SetTUIBookmarks([]string{"bad key"}); err == nil {
		t.Fatal("invalid key accepted")
	}
}

func TestPins_CorruptFileLeavesUntouched(t *testing.T) {
	// 1. Unparseable YAML: Init fails, and so does a save attempt.
	resetViper()
	t.Cleanup(resetViper)
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("JC_CONFIG", path)
	bad := "tui: [unclosed\n  pins: {{\n"
	os.WriteFile(path, []byte(bad), 0600)
	if err := Init(); err == nil {
		t.Fatal("Init accepted corrupt YAML")
	}
	if err := SavePins(scopeA, newPins()); err == nil {
		t.Fatal("SavePins overwrote corrupt file")
	}
	if b, _ := os.ReadFile(path); string(b) != bad {
		t.Fatal("corrupt file modified")
	}

	// 2. Valid YAML, malformed pins: load and save both error, bytes unchanged.
	for name, doc := range map[string]string{
		"unknown kind":     "tui:\n  pins:\n    - {id: x, kind: bogus, resource: users}\n",
		"bad id":           "tui:\n  pins:\n    - {id: \"resource:other\", kind: resource, resource: users}\n",
		"not a list":       "tui:\n  pins: nope\n",
		"credential field": "tui:\n  pins:\n    - {id: q, kind: query, resource: users, label: l, sort: password, scope: {profile: p, region: us}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := pinEnv(t, doc+"tui_marker: 1\n")
			if _, err := LoadPins(scopeA); err == nil {
				t.Fatal("LoadPins accepted malformed pins")
			}
			if err := SavePins(scopeA, []Pin{ResourcePin("users")}); err == nil {
				t.Fatal("SavePins overwrote malformed pins")
			}
			if err := SetTUIBookmarks([]string{"users"}); err == nil {
				t.Fatal("SetTUIBookmarks overwrote malformed pins")
			}
			if b, _ := os.ReadFile(p); string(b) != doc+"tui_marker: 1\n" {
				t.Fatal("file modified")
			}
		})
	}

	// 3. File corrupted on disk after Init: save refuses rather than clobber it.
	p := pinEnv(t, "tui:\n  bookmarks: [users]\n")
	os.WriteFile(p, []byte(bad), 0600)
	if err := SavePins(scopeA, newPins()); err == nil {
		t.Fatal("SavePins clobbered a file corrupted since Init")
	}
	if b, _ := os.ReadFile(p); string(b) != bad {
		t.Fatal("file modified")
	}
}

func TestPins_SameObjectIDTwoOrgsStaySeparate(t *testing.T) {
	pinEnv(t, "")
	if err := SavePins(scopeA, []Pin{ObjectPin(scopeA, "users", "same", "alice-in-A")}); err != nil {
		t.Fatal(err)
	}
	if got := mustLoad(t, scopeB); len(got) != 0 {
		t.Fatalf("org B sees org A pins: %+v", got)
	}
	if err := SavePins(scopeB, []Pin{ObjectPin(scopeB, "users", "same", "bob-in-B")}); err != nil {
		t.Fatal(err)
	}
	restart(t)
	a, b := mustLoad(t, scopeA), mustLoad(t, scopeB)
	if len(a) != 1 || a[0].Label != "alice-in-A" || len(b) != 1 || b[0].Label != "bob-in-B" {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
	// Region and profile also separate; zero scope never sees scoped pins.
	for _, s := range []PinScope{{Profile: "prod", OrgID: "org-a", Region: "eu"}, {Profile: "dev", OrgID: "org-a", Region: "us"}, {}} {
		if got := mustLoad(t, s); len(got) != 0 {
			t.Fatalf("scope %+v leaked %+v", s, got)
		}
	}
	// Clearing A's pins leaves B's alone; saving a foreign-scope pin is refused.
	if err := SavePins(scopeA, nil); err != nil {
		t.Fatal(err)
	}
	if len(mustLoad(t, scopeB)) != 1 {
		t.Fatal("clearing A removed B's pin")
	}
	if err := SavePins(scopeA, []Pin{ObjectPin(scopeB, "users", "x", "")}); err == nil {
		t.Fatal("saved a pin of another scope")
	}
}

func TestPins_Validation(t *testing.T) {
	q := func(f []PinFilter, sort string) Pin {
		return QueryPin(scopeA, "users", "l", "", f, sort)
	}
	bad := map[string]Pin{
		"empty resource":  ResourcePin(""),
		"bad resource":    ResourcePin("a:b"),
		"no scope":        ObjectPin(PinScope{}, "users", "1", ""),
		"no object id":    ObjectPin(scopeA, "users", "", ""),
		"bad op":          q([]PinFilter{{"name", "like", "x"}}, ""),
		"credential":      q([]PinFilter{{"api_key", "eq", "x"}}, ""),
		"credential sort": q(nil, "-passwordDate"),
		"empty query":     q(nil, ""),
		"ctrl in value":   q([]PinFilter{{"name", "eq", "a\x1bb"}}, ""),
		"stale id":        {ID: "query:users:zzz", Kind: PinQuery, Resource: "users", Label: "l", Sort: "name", Scope: scopeA},
	}
	for name, p := range bad {
		if err := p.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := q([]PinFilter{{"name", "eq", "x"}}, "-name").Validate(); err != nil {
		t.Errorf("valid query rejected: %v", err)
	}
	// Identity: label does not matter, content does.
	a := QueryPin(scopeA, "users", "one", "", []PinFilter{{"name", "eq", "x"}}, "")
	b := QueryPin(scopeA, "users", "two", "", []PinFilter{{"name", "eq", "x"}}, "")
	c := QueryPin(scopeA, "users", "one", "", []PinFilter{{"name", "eq", "y"}}, "")
	if a.ID != b.ID || a.ID == c.ID {
		t.Errorf("ids: %s %s %s", a.ID, b.ID, c.ID)
	}
}

func TestPins_DuplicateAndFilePerms(t *testing.T) {
	path := pinEnv(t, "")
	if err := SavePins(scopeA, []Pin{ResourcePin("users"), ResourcePin("users")}); err == nil {
		t.Fatal("duplicate accepted on save")
	}
	// Duplicates already on disk are collapsed on load, first one winning.
	restart(t)
	viper.Set(pinsKey, []map[string]any{ResourcePin("a").toMap(), ResourcePin("b").toMap(), ResourcePin("a").toMap()})
	if got := ids(mustLoad(t, scopeA)); !reflect.DeepEqual(got, []string{"resource:a", "resource:b"}) {
		t.Fatalf("got %v", got)
	}
	if err := SavePins(scopeA, newPins()); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0600 {
		t.Fatalf("perms %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(path + ".tmp.yaml"); err == nil {
		t.Fatal("temp file left behind")
	}
}

func TestPins_UnwritableKeepsOriginal(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	orig := "tui:\n  bookmarks: [users]\n"
	path := pinEnv(t, orig)
	dir := filepath.Dir(path)

	// Read-only file.
	os.Chmod(path, 0400)
	if err := SavePins(scopeA, newPins()); err == nil {
		t.Fatal("wrote a read-only file")
	}
	os.Chmod(path, 0600)

	// Read-only directory: the temp file cannot be created.
	os.Chmod(dir, 0500)
	defer os.Chmod(dir, 0700)
	if err := SavePins(scopeA, newPins()); err == nil {
		t.Fatal("wrote into read-only directory")
	}
	if err := SetTUIBookmarks([]string{"devices"}); err == nil {
		t.Fatal("SetTUIBookmarks wrote into read-only directory")
	}
	os.Chmod(dir, 0700)
	if b, _ := os.ReadFile(path); string(b) != orig {
		t.Fatalf("original changed: %q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("stray files: %v", ents)
	}
	// The failed save must not leak into this process either.
	if got := ids(mustLoad(t, scopeA)); !reflect.DeepEqual(got, []string{"resource:users"}) {
		t.Fatalf("in-memory state after failed save: %v", got)
	}
	// And once writable again, it works.
	if err := SavePins(scopeA, newPins()); err != nil {
		t.Fatal(err)
	}
}

// topKeys returns the file's top-level keys in file order.
func topKeys(t *testing.T, path string) []string {
	t.Helper()
	b, _ := os.ReadFile(path)
	var n yaml.Node
	if err := yaml.Unmarshal(b, &n); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for i := 0; i+1 < len(n.Content[0].Content); i += 2 {
		keys = append(keys, n.Content[0].Content[i].Value)
	}
	return keys
}

func TestPins_OtherKeysPreserved(t *testing.T) {
	path := pinEnv(t, DefaultConfig+"tui:\n  bookmarks: [users]\naliases:\n  ll: users list\nprofiles_extra: {z: 1, a: 2}\n")
	if err := SetProfileField("prod", "org_id", "o1"); err != nil { // normalise through viper's writer
		t.Fatal(err)
	}
	restart(t)
	strip := func() map[string]any {
		m := viper.AllSettings()
		if tui, ok := m["tui"].(map[string]any); ok {
			delete(tui, "pins")
		}
		return m
	}
	before, keysBefore := strip(), topKeys(t, path)

	if err := SavePins(scopeA, newPins()); err != nil {
		t.Fatal(err)
	}
	restart(t)
	if after := strip(); !reflect.DeepEqual(before, after) {
		t.Fatalf("settings changed\nbefore %v\n after %v", before, after)
	}
	keysAfter := topKeys(t, path)
	if !reflect.DeepEqual(keysBefore, keysAfter) {
		t.Fatalf("top-level keys changed/reordered\nbefore %v\n after %v", keysBefore, keysAfter)
	}
	if viper.GetString("profiles.prod.org_id") != "o1" || viper.GetString("aliases.ll") != "users list" {
		t.Fatal("profile/alias lost")
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "api_key: x") {
		t.Fatal("unexpected secret in file")
	}
}

func TestPins_EnvSecretsNotWritten(t *testing.T) {
	path := pinEnv(t, "")
	t.Setenv("JC_API_KEY", "super-secret-key")
	restart(t)
	if err := SavePins(scopeA, newPins()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "super-secret-key") {
		t.Fatal("env API key persisted by SavePins")
	}
}

func TestPins_EnvAskKeyNotWritten(t *testing.T) {
	path := pinEnv(t, "")
	t.Setenv("JC_ASK_API_KEY", "ask-secret")
	restart(t)
	if err := SavePins(scopeA, newPins()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "ask-secret") {
		t.Fatal("JC_ASK_API_KEY persisted")
	}
}

// N5: a bookmark save keeps the stored order of mixed pins.
func TestPins_SetTUIBookmarksKeepsMixedOrder(t *testing.T) {
	pinEnv(t, "")
	mixed := []Pin{ResourcePin("users"), ObjectPin(scopeA, "users", "5f1c", "jdoe"), ResourcePin("devices"),
		QueryPin(scopeA, "devices", "Stale", "mac", nil, "")}
	if err := SavePins(scopeA, mixed); err != nil {
		t.Fatal(err)
	}
	if err := SetTUIBookmarks([]string{"devices", "users", "groups"}); err != nil { // map order is random in callers
		t.Fatal(err)
	}
	restart(t)
	want := []string{"resource:users", "object:users:5f1c", "resource:devices", "resource:groups", ids(mixed)[3]}
	if got := ids(mustLoad(t, scopeA)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if err := SetTUIBookmarks([]string{"devices"}); err != nil {
		t.Fatal(err)
	}
	restart(t)
	want = []string{"object:users:5f1c", "resource:devices", ids(mixed)[3]}
	if got := ids(mustLoad(t, scopeA)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// N5: unknown top-level pin fields survive SetTUIBookmarks and SavePins,
// including a SavePins with rebuilt pins.
func TestPins_UnknownFieldsPreserved(t *testing.T) {
	path := pinEnv(t, `tui:
  pins:
    - {id: "resource:users", kind: resource, resource: users, color: red}
    - {id: "object:users:5f1c", kind: object, resource: users, object_id: 5f1c, label: jdoe, note: hi,
       scope: {profile: prod, org_id: org-a, region: us}}
`)
	if err := SetTUIBookmarks([]string{"users", "devices"}); err != nil {
		t.Fatal(err)
	}
	if err := SavePins(scopeA, []Pin{ObjectPin(scopeA, "users", "5f1c", "renamed"), ResourcePin("users")}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	for _, w := range []string{"color: red", "note: hi", "label: renamed"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("missing %q:\n%s", w, b)
		}
	}
}

// N5: legacy entries that cannot become pins are reported, and tui.bookmarks stays.
func TestPins_LegacyInvalidWarned(t *testing.T) {
	pinEnv(t, "tui:\n  bookmarks: [users, \"bad key\", devices]\n")
	if w := LegacyBookmarkWarnings(); len(w) != 1 || !strings.Contains(w[0], "bad key") {
		t.Fatalf("warnings = %v", w)
	}
	w, err := SaveTUIBookmarks([]string{"users"})
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != 1 || !strings.Contains(w[0], "bad key") {
		t.Fatalf("returned warnings = %v", w)
	}
	if w := LegacyBookmarkWarnings(); w != nil {
		t.Fatalf("typed pins exist; warnings = %v", w)
	}
	if got := viper.GetStringSlice("tui.bookmarks"); len(got) != 3 {
		t.Fatalf("legacy list rewritten: %v", got)
	}
}
