package cmd

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/TheJumpCloud/jc-cli/internal/config"
)

// A config write must not copy env credentials or global flags to disk.
func TestConfigSet_DoesNotPersistEnvOrFlags(t *testing.T) {
	setupUsersTest(t)
	t.Setenv("JC_API_KEY", "sk-LEAKTEST")
	t.Setenv("JC_ASK_API_KEY", "ask-LEAK")
	path := os.Getenv("JC_CONFIG")

	cmd := NewRootCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"config", "set", "defaults.limit", "50", "--force", "--plan", "--verbose"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute error: %v", err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "LEAK") {
		t.Errorf("credential leaked:\n%s", got)
	}
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	all := v.AllSettings()
	for _, k := range []string{"force", "plan", "verbose", "quiet", "api_key"} {
		if _, ok := all[k]; ok {
			t.Errorf("top-level %q persisted:\n%s", k, got)
		}
	}
	if v.GetInt("defaults.limit") != 50 {
		t.Errorf("defaults.limit not persisted:\n%s", got)
	}
	if v.GetString("profiles.default.api_key") != "test-key-1234" {
		t.Errorf("on-disk profile key lost:\n%s", got)
	}
}

// B4 (R3): with global flags bound and env set, a bookmark save and a pin save
// write none of them and no default keys; a profile api_key still persists.
func TestTUISaves_DoNotPersistFlagsOrEnv(t *testing.T) {
	setupUsersTest(t)
	path := os.Getenv("JC_CONFIG")
	t.Setenv("JC_API_KEY", "sk-ENVLEAK")
	t.Setenv("JC_ASK_API_KEY", "ask-ENVLEAK")
	t.Setenv("JC_OUTPUT", "yaml")

	cmd := NewRootCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"config", "get", "defaults.limit", "--force", "--plan", "--verbose", "--no-cache", "--org", "zzz", "--api-key", "sk-FLAGLEAK"})
	_ = cmd.Execute() // binds the pflags; the result is irrelevant

	// viper must still see the leaks, or this test proves nothing.
	if !viper.GetBool("force") || viper.GetString("defaults.output") != "yaml" {
		t.Fatal("test setup: flag/env values should be visible in viper")
	}

	check := func(step string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		v := viper.New()
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"force", "plan", "verbose", "no-cache", "org", "all", "brief", "ids", "query", "api_key"} {
			if _, ok := v.AllSettings()[k]; ok {
				t.Errorf("%s: top-level %q persisted:\n%s", step, k, b)
			}
		}
		if strings.Contains(string(b), "LEAK") || strings.Contains(string(b), "zzz") || v.GetString("defaults.output") == "yaml" {
			t.Errorf("%s: flag/env value persisted:\n%s", step, b)
		}
		if v.IsSet("defaults.limit") != false || v.GetString("profiles.default.api_key") != "test-key-1234" {
			t.Errorf("%s: unexpected content:\n%s", step, b)
		}
	}

	if err := config.SetTUIBookmarks([]string{"users", "devices"}); err != nil {
		t.Fatal(err)
	}
	check("SetTUIBookmarks")
	if err := config.SavePins(config.PinScope{}, []config.Pin{config.ResourcePin("users")}); err != nil {
		t.Fatal(err)
	}
	check("SavePins")

	if err := config.SetProfileField("default", "api_key", "NEWKEY"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "NEWKEY") {
		t.Errorf("profile api_key not persisted:\n%s", b)
	}
}
