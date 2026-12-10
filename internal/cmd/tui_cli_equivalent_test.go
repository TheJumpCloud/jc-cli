package cmd

import (
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/screen"
)

// Every argv the TUI can show (screen.CLIEquivalent) must name a real, read-only
// command and only flags that command accepts.
func TestTUICLIEquivalentUsesRealFlags(t *testing.T) {
	registry := map[string]bool{}
	for _, e := range tui.BuildRegistry() {
		registry[e.Key] = true
	}
	eq := []filter.Expression{{Field: "name", Operator: "eq", Value: "x"}}
	for _, key := range screen.CLITargetKeys() {
		if !registry[key] {
			t.Errorf("%s: not a TUI registry key", key)
		}
		views := []screen.CLIView{
			{Key: key, Profile: "p"},
			{Key: key, ID: "abc", Profile: "p"},
			{Key: key, Filters: eq, Search: "s", Sort: "-name", Profile: "p"},
			{Key: key, Filters: eq, Profile: "p"},
			{Key: key, Search: "s"},
			{Key: key, Sort: "name"},
		}
		emitted := 0
		for _, v := range views {
			argv, err := screen.CLIEquivalent(v)
			if err != nil {
				continue // the table says the CLI cannot express it
			}
			emitted++
			root := NewRootCmd()
			// Longest prefix of argv[1:] that resolves to a command; the rest are args and flags.
			c, rest, err := root.Find(argv[1:])
			if err != nil || c == root {
				t.Errorf("%v: no such command: %v", argv, err)
				continue
			}
			if verb := c.Name(); verb != "list" && verb != "get" {
				t.Errorf("%v: resolves to %q, not list/get", argv, c.CommandPath())
			}
			if class, ok := tuiCommandClass(c.CommandPath()); !ok || class != "read-only" {
				t.Errorf("%v: %q class %q, want read-only", argv, c.CommandPath(), class)
			}
			if err := c.ParseFlags(rest); err != nil {
				t.Errorf("%v: %v", argv, err)
			}
			if strings.Contains(strings.Join(argv, " "), "api-key") {
				t.Errorf("%v: secret flag", argv)
			}
		}
		if emitted == 0 {
			t.Errorf("%s: no expressible view at all", key)
		}
	}
}

// The table may withhold a flag the command has (different syntax), never allow one it lacks.
func TestTUICLIEquivalentTableNeverInventsFlags(t *testing.T) {
	for _, key := range screen.CLITargetKeys() {
		list := func(v screen.CLIView) bool { _, err := screen.CLIEquivalent(v); return err == nil }
		path, err := screen.CLIEquivalent(screen.CLIView{Key: key})
		if err != nil {
			t.Fatal(err)
		}
		c, _, _ := NewRootCmd().Find(path[1:])
		for flag, v := range map[string]screen.CLIView{
			"filter": {Key: key, Filters: []filter.Expression{{Field: "a", Operator: "eq", Value: "b"}}},
			"search": {Key: key, Search: "s"},
			"sort":   {Key: key, Sort: "a"},
		} {
			if has := c.Flags().Lookup(flag) != nil; list(v) && !has {
				t.Errorf("%s --%s: table allows a flag the command lacks", key, flag)
			}
		}
		_, getErr := screen.CLIEquivalent(screen.CLIView{Key: key, ID: "abc"})
		g, _, _ := NewRootCmd().Find(append(append([]string{}, path[1:len(path)-1]...), "get"))
		if hasGet := g != nil && g.Name() == "get"; getErr == nil && !hasGet {
			t.Errorf("%s get: table allows a get the CLI lacks", key)
		}
	}
}
