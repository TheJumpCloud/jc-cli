package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// persistEnv points JC_CONFIG at a temp file holding initial (may be empty to
// leave no file), clears the env that Init binds, and runs Init.
func persistEnv(t *testing.T, initial string) string {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)
	for _, k := range []string{"JC_API_KEY", "JC_ASK_API_KEY", "JC_ORG_ID", "JC_PROFILE", "JC_OUTPUT", "JC_NO_COLOR", "NO_COLOR"} {
		t.Setenv(k, "")
	}
	path := filepath.Join(t.TempDir(), "jc", "config.yaml")
	t.Setenv("JC_CONFIG", path)
	if initial != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Init(); err != nil {
		t.Fatal(err)
	}
	return path
}

// topLevel reports whether key is a top-level key in the file at path.
func topLevel(t *testing.T, path, key string) bool {
	t.Helper()
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	_, ok := v.AllSettings()[key]
	return ok
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWrite_EnvAndFlagValuesNotPersisted(t *testing.T) {
	path := persistEnv(t, "")
	t.Setenv("JC_API_KEY", "sk-LEAKTEST")
	t.Setenv("JC_ASK_API_KEY", "ask-LEAK")

	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	for _, n := range []string{"force", "plan", "verbose"} {
		fs.Bool(n, false, "")
		_ = viper.BindPFlag(n, fs.Lookup(n))
	}
	fs.Bool("quiet", false, "")
	_ = viper.BindPFlag("quiet", fs.Lookup("quiet"))
	if err := fs.Parse([]string{"--force", "--plan", "--verbose"}); err != nil {
		t.Fatal(err)
	}
	if !viper.GetBool("force") || viper.GetString("api_key") != "sk-LEAKTEST" {
		t.Fatal("test setup: env/flag values should be visible in viper")
	}

	if err := SetConfigValue("defaults.limit", "50"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, path)
	if strings.Contains(got, "LEAK") {
		t.Errorf("credential leaked:\n%s", got)
	}
	for _, bad := range []string{"force", "plan", "verbose", "quiet", "api_key"} {
		if topLevel(t, path, bad) {
			t.Errorf("top-level %q written:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "limit: 50") {
		t.Errorf("explicit set missing:\n%s", got)
	}
}

func TestWrite_ExplicitSetsPersist(t *testing.T) {
	path := persistEnv(t, "")
	if err := SetProfileField("prod", "api_key", "jca_secret"); err != nil {
		t.Fatal(err)
	}
	if err := SetTUIBookmarks([]string{"users", "devices"}); err != nil {
		t.Fatal(err)
	}
	if err := SetActiveProfile("prod"); err != nil {
		t.Fatal(err)
	}
	if err := PersistSet("insights.saved_searches.s1", map[string]any{"service": "sso"}); err != nil {
		t.Fatal(err)
	}
	// Reload from disk in a clean viper.
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if v.GetString("profiles.prod.api_key") != "jca_secret" ||
		v.GetString("active_profile") != "prod" ||
		len(v.GetStringSlice("tui.bookmarks")) != 0 || // legacy list is never written
		len(v.Get("tui.pins").([]any)) != 2 ||
		v.GetString("insights.saved_searches.s1.service") != "sso" {
		t.Errorf("explicit sets not persisted:\n%s", readFile(t, path))
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}

func TestWrite_ExplicitSetBeatsEnv(t *testing.T) {
	path := persistEnv(t, "")
	t.Setenv("JC_OUTPUT", "json")
	if err := Init(); err != nil { // pick up the env binding
		t.Fatal(err)
	}
	_ = viper.BindEnv("defaults.output", "JC_OUTPUT")
	if err := SetConfigValue("defaults.output", "table"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.Contains(got, "output: table") {
		t.Errorf("want output: table on disk, got:\n%s", got)
	}
	// An env-bound key nobody set must not be written even when another key is.
	_ = viper.BindEnv("defaults.pager", "JC_PAGER_X")
	t.Setenv("JC_PAGER_X", "less-from-env")
	if err := SetConfigValue("defaults.limit", "7"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readFile(t, path), "less-from-env") {
		t.Error("env-only value leaked")
	}
}

func TestWrite_PreservesUnknownKeys(t *testing.T) {
	path := persistEnv(t, "custom_top: keep\nfuture:\n  nested:\n    deep: 1\naliases:\n  ls: users list\nprofiles:\n  a:\n    org_id: o1\n    extra: x\n")
	if err := SetConfigValue("defaults.limit", "5"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, path)
	for _, want := range []string{"custom_top: keep", "deep: 1", "ls: users list", "org_id: o1", "extra: x", "limit: 5"} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q:\n%s", want, got)
		}
	}
}

func TestWrite_DropsFlagMirrorsKeepsTopLevelAPIKey(t *testing.T) {
	path := persistEnv(t, "api_key: deliberate\nforce: true\nplan: true\nverbose: true\nquiet: false\nno-cache: false\nnon-interactive: false\nactive_profile: default\n")
	if w := FileWarnings(); len(w) != 3 {
		t.Errorf("FileWarnings = %v, want api_key+force+plan", w)
	}
	if err := SetConfigValue("defaults.limit", "5"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, path)
	for _, bad := range []string{"force", "plan", "verbose", "quiet", "no-cache", "non-interactive"} {
		if topLevel(t, path, bad) {
			t.Errorf("polluted key %q survived:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "api_key: deliberate") {
		t.Errorf("top-level api_key must be left alone:\n%s", got)
	}
}

func TestWrite_FailureKeepsOriginalAndNoTemp(t *testing.T) {
	orig := "active_profile: default\n"
	path := persistEnv(t, orig)
	// A directory squatting on the rename target makes the final rename fail.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SetConfigValue("defaults.limit", "9"); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(path + ".tmp.yaml"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind: %v", err)
	}
	// The failed key must not ride along on a later successful write.
	_ = os.Remove(path)
	if err := os.WriteFile(path, []byte(orig), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SetConfigValue("defaults.output", "csv"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); strings.Contains(got, "limit: 9") || !strings.Contains(got, "active_profile: default") {
		t.Errorf("unexpected content:\n%s", got)
	}
}

func TestWrite_UnparseableFileIsNotOverwritten(t *testing.T) {
	path := persistEnv(t, "active_profile: default\n")
	bad := "this: is: not: yaml: [\n"
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SetConfigValue("defaults.limit", "5"); err == nil {
		t.Fatal("expected an error")
	}
	if readFile(t, path) != bad {
		t.Error("unparseable config was overwritten")
	}
	if _, err := os.Stat(path + ".tmp.yaml"); !os.IsNotExist(err) {
		t.Error("temp file left behind")
	}
}
