package screen

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/filter"
)

// ErrNotExpressible means the CLI has no read-only command for the view, so the
// TUI must not offer a CLI equivalent for it.
var ErrNotExpressible = errors.New("no CLI equivalent for this view")

// CLIView is the part of a TUI view a CLI command can reproduce.
type CLIView struct {
	Key     string              // registry key, e.g. "users"
	ID      string              // non-empty for a detail view (jc ... get <id>)
	Filters []filter.Expression // active filter expressions
	Search  string
	Sort    string // sort field, "-" prefixed for descending
	Profile string // effective profile; "" or "default" adds no --org
}

// cliTarget is one resource's read-only commands and the flags its list accepts.
// Only flags verified against the cobra tree appear here
// (internal/cmd/tui_cli_equivalent_test.go fails if one does not exist).
type cliTarget struct {
	path                 string // command words between "jc" and the verb
	filter, search, sort bool   // list flags
	get                  bool   // "<path> get <id>" exists
}

var cliTargets = map[string]cliTarget{
	"users":                 {"users", true, true, true, true},
	"devices":               {"devices", true, true, true, true},
	"commands":              {"commands", true, true, true, true},
	"user-groups":           {"groups user", true, false, true, true},
	"device-groups":         {"groups device", true, false, true, true},
	"health-rules":          {"alerts rules", true, false, true, true},
	"ad":                    {"ad", true, false, true, true},
	"policies":              {"policies", true, false, true, true},
	"policy-groups":         {"policy-groups", true, false, true, true},
	"software":              {"software", true, false, true, true},
	"apps":                  {"apps", true, false, true, true},
	"ldap":                  {"ldap", true, false, true, true},
	"radius":                {"radius", true, false, true, true},
	"roles":                 {"roles", true, false, true, true},
	"admins":                {"admins", true, false, true, true},
	"auth-policies":         {"auth-policies", true, false, true, true},
	"iplists":               {"iplists", true, false, true, true},
	"alerts":                {"alerts", true, false, true, true},
	"notification-channels": {"notification-channels", true, false, true, true},
	"service-accounts":      {"service-accounts", true, false, true, true},
	"saved-views":           {"saved-views", true, false, true, true},
	"saas-management":       {"saas-management", true, false, true, true},
	"agent-groups":          {"agent-groups", false, false, true, true}, // its --filter takes field:op:value, not the TUI syntax
	"policy-templates":      {"policy-templates", true, false, false, true},
	"app-templates":         {"app-templates", false, false, true, true},
	"identity-providers":    {"identity-providers", false, false, false, true},
	"workflows":             {"workflows", false, false, false, true},
	"apple-mdm":             {"apple-mdm", false, false, false, true},
	"agents":                {"agents", false, false, false, true},
	"workday":               {"workday", false, false, false, true},
	"duo":                   {"duo", false, false, false, true},
	"org":                   {"org", false, false, false, true},
	"user-states":           {"user-states", false, false, false, true},
	"password-policies":     {"password-policies", false, false, false, true},
	"directories":           {"directories", false, false, false, false},
}

// CLIEquivalent returns the read-only jc argv that reproduces v, or an error
// wrapping ErrNotExpressible. Values are never dropped silently: a filter,
// search or sort the command cannot take makes the whole view inexpressible.
// It carries a profile name at most, never an API key or other secret.
func CLIEquivalent(v CLIView) ([]string, error) {
	t, ok := cliTargets[v.Key]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNotExpressible, v.Key)
	}
	argv := append([]string{"jc"}, strings.Fields(t.path)...)
	if v.ID != "" {
		if !t.get || strings.HasPrefix(v.ID, "-") {
			return nil, fmt.Errorf("%w: detail of %q", ErrNotExpressible, v.Key)
		}
		argv = append(argv, "get", v.ID)
	} else {
		argv = append(argv, "list")
		if len(v.Filters) > 0 {
			if !t.filter {
				return nil, fmt.Errorf("%w: %q has no --filter", ErrNotExpressible, v.Key)
			}
			for _, f := range v.Filters {
				s, ok := filterArg(f)
				if !ok {
					return nil, fmt.Errorf("%w: filter on %q", ErrNotExpressible, f.Field)
				}
				argv = append(argv, "--filter="+s)
			}
		}
		if v.Search != "" {
			if !t.search {
				return nil, fmt.Errorf("%w: %q has no --search", ErrNotExpressible, v.Key)
			}
			argv = append(argv, "--search="+v.Search)
		}
		if v.Sort != "" {
			if !t.sort {
				return nil, fmt.Errorf("%w: %q has no --sort", ErrNotExpressible, v.Key)
			}
			argv = append(argv, "--sort="+v.Sort)
		}
	}
	if v.Profile != "" && v.Profile != "default" {
		argv = append(argv, "--org="+v.Profile)
	}
	for _, a := range argv {
		if strings.IndexFunc(a, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("%w: control characters in value", ErrNotExpressible)
		}
	}
	return argv, nil
}

// CLIEquivalentString is CLIEquivalent as one copy-pasteable POSIX shell line.
func CLIEquivalentString(v CLIView) (string, error) {
	argv, err := CLIEquivalent(v)
	if err != nil {
		return "", err
	}
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = shellQuoteArg(a)
	}
	return strings.Join(parts, " "), nil
}

// filterArg formats f for --filter, but only in a form filter.Parse reads
// back to exactly f; fields or values holding operator characters misparse.
func filterArg(f filter.Expression) (string, bool) {
	sym := map[string]string{"eq": "=", "ne": "!=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[f.Operator]
	if sym == "" {
		return "", false
	}
	s := f.Field + sym + f.Value
	if got, err := filter.Parse(s); err != nil || got != f {
		return "", false
	}
	return s, true
}

// shellQuoteArg single-quotes the value of a --flag=value pair or a bare word
// unless it is made only of shell-safe characters.
func shellQuoteArg(a string) string {
	prefix, val := "", a
	if strings.HasPrefix(a, "--") {
		if i := strings.IndexByte(a, '='); i > 0 {
			prefix, val = a[:i+1], a[i+1:]
		}
	}
	return prefix + shellQuote(val)
}

func shellQuote(s string) string {
	safe := s != ""
	for _, r := range s {
		if !(r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_@%+=:,./-", r))) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CLITargetKeys lists the registry keys with a CLI equivalent (for tests).
func CLITargetKeys() []string {
	keys := make([]string, 0, len(cliTargets))
	for k := range cliTargets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
