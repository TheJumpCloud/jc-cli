package cmd

import (
	"github.com/spf13/viper"
	"testing"
)

func TestTUISessionSnapshot(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("active_profile", "staging")
	viper.Set("profiles.staging.org_id", "org1")
	viper.Set("profiles.staging.auth_profile_role", "read_only")
	s := newTUISession()
	viper.Set("active_profile", "other")
	if s.Profile() != "staging" || s.OrgID() != "org1" || s.Role() != "read_only" || s.Fetcher() == nil {
		t.Fatal("invalid snapshot")
	}
	if newTUISession().Epoch() == s.Epoch() {
		t.Fatal("epoch reused")
	}
}
func TestTUIClassWorstCase(t *testing.T) {
	if commandClass["jc tui"] != ClassDestructive {
		t.Fatal("TUI must be destructive")
	}
}
