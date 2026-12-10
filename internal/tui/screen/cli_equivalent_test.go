package screen

import (
	"errors"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/filter"
)

func TestEquivalentFormatting(t *testing.T) {
	eq := func(f, v string) filter.Expression { return filter.Expression{Field: f, Operator: "eq", Value: v} }
	tests := []struct {
		name string
		v    CLIView
		want string
	}{
		{"plain list", CLIView{Key: "users"}, "jc users list"},
		{"nested group path", CLIView{Key: "user-groups", Sort: "-name"}, "jc groups user list --sort=-name"},
		{"nested health rules", CLIView{Key: "health-rules"}, "jc alerts rules list"},
		{"filter search sort", CLIView{Key: "users", Filters: []filter.Expression{eq("department", "Engineering")}, Search: "ann smith", Sort: "-created"},
			"jc users list --filter=department=Engineering --search='ann smith' --sort=-created"},
		{"quote escaping", CLIView{Key: "devices", Search: "o'brien; rm -rf $HOME"}, `jc devices list --search='o'\''brien; rm -rf $HOME'`},
		{"dash search", CLIView{Key: "users", Search: "-x"}, "jc users list --search=-x"},
		{"operator char in value", CLIView{Key: "users", Filters: []filter.Expression{eq("name", "a=b")}}, "jc users list --filter=name=a=b"},
		{"non-default profile", CLIView{Key: "users", Profile: "prod eu"}, "jc users list --org='prod eu'"},
		{"default profile", CLIView{Key: "users", Profile: "default"}, "jc users list"},
		{"detail", CLIView{Key: "users", ID: "5f0c1a", Profile: "prod"}, "jc users get 5f0c1a --org=prod"},
		{"detail nested", CLIView{Key: "device-groups", ID: "g 1"}, "jc groups device get 'g 1'"},
	}
	for _, tc := range tests {
		got, err := CLIEquivalentString(tc.v)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestEquivalentNotExpressible(t *testing.T) {
	eq := filter.Expression{Field: "a", Operator: "eq", Value: "b"}
	tests := map[string]CLIView{
		"unknown key":        {Key: "recipes"},
		"filter w/o flag":    {Key: "workflows", Filters: []filter.Expression{eq}},
		"search w/o flag":    {Key: "policies", Search: "x"},
		"sort w/o flag":      {Key: "org", Sort: "name"},
		"detail w/o get":     {Key: "directories", ID: "x"},
		"dash id":            {Key: "users", ID: "-rf"},
		"control chars":      {Key: "users", Search: "a\x1b[2Jb"},
		"newline in profile": {Key: "users", Profile: "a\nb"},
		"unreadable filter":  {Key: "users", Filters: []filter.Expression{{Field: "a", Operator: "eq", Value: "x!=y"}}},
		"bad operator":       {Key: "users", Filters: []filter.Expression{{Field: "a", Operator: "like", Value: "x"}}},
	}
	for name, v := range tests {
		argv, err := CLIEquivalent(v)
		if !errors.Is(err, ErrNotExpressible) || argv != nil {
			t.Errorf("%s: argv %v err %v", name, argv, err)
		}
	}
}

func TestEquivalentFilterRoundTrips(t *testing.T) {
	for _, op := range []string{"eq", "ne", "gt", "gte", "lt", "lte"} {
		f := filter.Expression{Field: "created", Operator: op, Value: "2024-01-01"}
		s, ok := filterArg(f)
		if got, err := filter.Parse(s); !ok || err != nil || got != f {
			t.Errorf("%s: %q -> %v %v", op, s, got, err)
		}
	}
}

func TestEquivalentNeverCarriesSecrets(t *testing.T) {
	for _, k := range CLITargetKeys() {
		s, err := CLIEquivalentString(CLIView{Key: k, Profile: "prod"})
		if err != nil || strings.Contains(s, "api-key") || strings.Contains(s, "JC_API_KEY") {
			t.Errorf("%s: %q %v", k, s, err)
		}
	}
}
